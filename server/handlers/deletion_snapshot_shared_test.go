//go:build deletion_snapshot_diagnostic

package handlers

import (
	"context"
	"testing"

	"github.com/gofrs/uuid"
	"github.com/meshery/meshery/server/models"
	"github.com/meshery/meshery/server/models/connections"
	meshsyncmodel "github.com/meshery/meshsync/pkg/model"
	"github.com/stretchr/testify/require"
)

// TestDeletionSnapshotSequentialReferences characterizes the risk of using an
// unfiltered snapshot as the reference count after a status-only deletion.
// Use real local persistence and the production flush function; no mock DB.
func TestDeletionSnapshotSequentialReferences(t *testing.T) {
	_, provider := newDeleteConnectionFixture(t)
	db := provider.GenericPersister
	require.NoError(t, db.AutoMigrate(
		&meshsyncmodel.KubernetesResource{},
		&meshsyncmodel.KubernetesKeyValue{},
		&meshsyncmodel.KubernetesResourceSpec{},
		&meshsyncmodel.KubernetesResourceStatus{},
		&meshsyncmodel.KubernetesResourceObjectMeta{},
	))
	serverID := uuid.Must(uuid.NewV4())
	seed := func(name string) models.K8sContext {
		t.Helper()
		conn, err := provider.ConnectionPersister.SaveConnection(&connections.Connection{
			Name: name, Kind: "kubernetes", ConnectionType: "platform", Status: connections.CONNECTED,
		})
		require.NoError(t, err)
		kctx := models.K8sContext{
			ID: conn.ID.String(), ConnectionID: conn.ID.String(), Name: name, KubernetesServerID: &serverID,
		}
		require.NoError(t, db.Create(&kctx).Error)
		return kctx
	}
	first, second := seed("first"), seed("second")
	require.NoError(t, db.Create(&meshsyncmodel.KubernetesResource{
		ID: "shared-inventory", ClusterID: serverID.String(), Kind: "Namespace", APIVersion: "v1",
	}).Error)
	deleteAndFlush := func(target models.K8sContext) {
		t.Helper()
		id := uuid.FromStringOrNil(target.ConnectionID)
		snapshot, err := loadContextsForStatusDeletion(provider, "", id)
		require.NoError(t, err)
		_, err = provider.UpdateConnectionById("", &connections.ConnectionPayload{
			ID: id, Status: connections.DELETED,
		}, id.String())
		require.NoError(t, err)
		ctx := context.WithValue(context.Background(), models.AllKubeClusterKey, snapshot)
		models.FlushMeshSyncData(ctx, target, provider, nil, "", nil, nil)
	}
	count := func() int64 {
		t.Helper()
		var n int64
		require.NoError(t, db.Model(&meshsyncmodel.KubernetesResource{}).Where("cluster_id = ?", serverID.String()).Count(&n).Error)
		return n
	}
	deleteAndFlush(first)
	require.EqualValues(t, 1, count(), "remaining connection must retain shared inventory")
	deleteAndFlush(second)
	require.Zero(t, count(), "last deletion must not count the already-deleted connection")
}

// TestDeletionSnapshotConcurrentReferences forces the bulk-delete interleaving
// in which both handlers capture a complete snapshot before either persists its
// status. No goroutine scheduling or timing assumptions are required.
func TestDeletionSnapshotConcurrentReferences(t *testing.T) {
	_, provider := newDeleteConnectionFixture(t)
	db := provider.GenericPersister
	require.NoError(t, db.AutoMigrate(
		&meshsyncmodel.KubernetesResource{},
		&meshsyncmodel.KubernetesKeyValue{},
		&meshsyncmodel.KubernetesResourceSpec{},
		&meshsyncmodel.KubernetesResourceStatus{},
		&meshsyncmodel.KubernetesResourceObjectMeta{},
	))
	serverID := uuid.Must(uuid.NewV4())
	seed := func(name string) models.K8sContext {
		t.Helper()
		conn, err := provider.ConnectionPersister.SaveConnection(&connections.Connection{
			Name: name, Kind: "kubernetes", ConnectionType: "platform", Status: connections.CONNECTED,
		})
		require.NoError(t, err)
		kctx := models.K8sContext{
			ID: conn.ID.String(), ConnectionID: conn.ID.String(), Name: name, KubernetesServerID: &serverID,
		}
		require.NoError(t, db.Create(&kctx).Error)
		return kctx
	}
	first, second := seed("first"), seed("second")
	require.NoError(t, db.Create(&meshsyncmodel.KubernetesResource{
		ID: "shared-inventory", ClusterID: serverID.String(), Kind: "Namespace", APIVersion: "v1",
	}).Error)
	// Both requests observe the original state before either changes it.
	targets := []models.K8sContext{first, second}
	snapshots := make([][]*models.K8sContext, len(targets))
	for i, target := range targets {
		id := uuid.FromStringOrNil(target.ConnectionID)
		snapshot, err := loadContextsForStatusDeletion(provider, "", id)
		require.NoError(t, err)
		require.Len(t, snapshot, 2, "both connections are live at snapshot time")
		snapshots[i] = snapshot
	}
	for _, target := range targets {
		id := uuid.FromStringOrNil(target.ConnectionID)
		_, err := provider.UpdateConnectionById("", &connections.ConnectionPayload{
			ID: id, Status: connections.DELETED,
		}, id.String())
		require.NoError(t, err)
	}
	for i, target := range targets {
		ctx := context.WithValue(context.Background(), models.AllKubeClusterKey, snapshots[i])
		models.FlushMeshSyncData(ctx, target, provider, nil, "", nil, nil)
	}
	var count int64
	require.NoError(t, db.Model(&meshsyncmodel.KubernetesResource{}).Where("cluster_id = ?", serverID.String()).Count(&count).Error)
	require.Zero(t, count, "concurrent deletion snapshots must not keep inventory after both connections are deleted")
}
