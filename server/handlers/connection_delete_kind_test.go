//go:build kind_integration

package handlers

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid"
	"github.com/meshery/meshery/server/machines"
	"github.com/meshery/meshery/server/machines/kubernetes"
	"github.com/meshery/meshery/server/models"
	"github.com/meshery/meshery/server/models/connections"
	"github.com/meshery/meshkit/models/events"
	meshsyncmodel "github.com/meshery/meshsync/pkg/model"
	"github.com/stretchr/testify/require"
)

// staleDeleteContextProvider simulates a cached context whose cluster identity
// is missing, although the pre-deletion listing still contains that identity.
// All persistence and list operations use the actual local provider.
type staleDeleteContextProvider struct {
	models.Provider
	flushed chan events.Event
}

func (p *staleDeleteContextProvider) GetK8sContext(token, id string) (models.K8sContext, error) {
	ctx, err := p.Provider.GetK8sContext(token, id)
	ctx.KubernetesServerID = nil
	return ctx, err
}

func (p *staleDeleteContextProvider) PersistSystemEvent(event events.Event) (models.PersistedEvent, error) {
	stored, err := p.Provider.PersistSystemEvent(event)
	if event.Category == "meshsync" && event.Action == "flush" {
		p.flushed <- event
	}
	return stored, err
}

// TestKindConnectionDeletionSnapshot uses a real disposable cluster identity,
// actual PUT handler, FSM delete action and local database. The inventory row
// is seeded rather than collected by a running MeshSync controller.
func TestKindConnectionDeletionSnapshot(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	uid, err := exec.CommandContext(ctx, "kubectl", "--context", "kind-connection-delete", "get", "namespace", "kube-system", "-o", "jsonpath={.metadata.uid}").Output()
	require.NoError(t, err, "disposable Kind cluster must be reachable")
	serverID, err := uuid.FromString(strings.TrimSpace(string(uid)))
	require.NoError(t, err)
	require.NotEqual(t, uuid.Nil, serverID)

	h, local := newDeleteConnectionFixture(t)
	db := local.GenericPersister
	sqlDB, err := db.DB.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(
		&meshsyncmodel.KubernetesResource{},
		&meshsyncmodel.KubernetesKeyValue{},
		&meshsyncmodel.KubernetesResourceSpec{},
		&meshsyncmodel.KubernetesResourceStatus{},
		&meshsyncmodel.KubernetesResourceObjectMeta{},
	))
	conn, err := local.ConnectionPersister.SaveConnection(&connections.Connection{
		Name: "kind-deletion", Kind: "kubernetes", ConnectionType: "platform", Status: connections.CONNECTED,
	})
	require.NoError(t, err)
	kctx := models.K8sContext{ID: conn.ID.String(), Name: conn.Name, ConnectionID: conn.ID.String(), KubernetesServerID: &serverID}
	require.NoError(t, db.Create(&kctx).Error)
	require.NoError(t, db.Create(&meshsyncmodel.KubernetesResource{
		ID: "kind-deletion-resource", ClusterID: serverID.String(), Kind: "Namespace", APIVersion: "v1",
	}).Error)

	provider := &staleDeleteContextProvider{Provider: local, flushed: make(chan events.Event, 1)}
	kctx.KubernetesServerID = nil
	sm := &machines.StateMachine{
		ID: conn.ID, Name: "kubernetes", CurrentState: machines.CONNECTED,
		InitialState: machines.InitialState, PreviousState: machines.InitialState,
		Log: h.log, Provider: provider, Context: &kubernetes.MachineCtx{K8sContext: kctx},
		States: machines.States{
			machines.CONNECTED: machines.State{Events: machines.Events{machines.Delete: machines.DELETED}},
			machines.DELETED: machines.State{Action: &kubernetes.DeleteAction{}},
		},
	}
	tracker := h.ConnectionToStateMachineInstanceTracker
	tracker.Add(conn.ID, sm)
	rec := putConnectionBody(h, provider, conn.ID.String(), `{"status":"deleted"}`)
	require.Equal(t, 200, rec.Code, rec.Body.String())
	var response connections.Connection
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &response))
	require.Equal(t, conn.ID, response.ID)
	require.Equal(t, conn.Name, response.Name)
	require.Equal(t, connections.DELETED, response.Status)

	var event events.Event
	select {
	case event = <-provider.flushed:
	case <-time.After(15 * time.Second):
		t.Fatal("timed out waiting for actual MeshSync flush event")
	}
	// Wait for the FSM's persistence and tracker removal before closing DB.
	require.Eventually(t, func() bool {
		_, exists := tracker.Get(conn.ID)
		return !exists
	}, 5*time.Second, 10*time.Millisecond)
	require.Equal(t, events.Informational, event.Severity, event.Description)
	require.Contains(t, event.Description, "MeshSync data flushed")
	var count int64
	require.NoError(t, db.Model(&meshsyncmodel.KubernetesResource{}).Where("cluster_id = ?", serverID.String()).Count(&count).Error)
	require.Zero(t, count, "cluster inventory should be removed")
}
