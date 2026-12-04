package models

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/gofrs/uuid"
	"github.com/meshery/meshery/server/models/connections"
	"github.com/meshery/schemas/models/core"
)

type statusDeletionSnapshotKey struct{}

// WithStatusDeletionSnapshot preserves pre-update context identity while marking
// this status deletion for a fresh reference listing at cleanup time.
func WithStatusDeletionSnapshot(ctx context.Context, contexts []*K8sContext) context.Context {
	return context.WithValue(context.WithValue(ctx, AllKubeClusterKey, contexts), statusDeletionSnapshotKey{}, true)
}

// LoadContextSnapshotByStatus validates completeness for both unfiltered and
// status-specific context snapshots.
func LoadContextSnapshotByStatus(provider interface {
	GetK8sContexts(token, page, pageSize, search, order, status string, withCredentials bool) ([]byte, error)
}, token, status string) ([]*K8sContext, error) {
	const pageSize = 100
	var contexts []*K8sContext
	var expectedTotal int
	seen := make(map[string]struct{})
	for page := 0; ; page++ {
		data, err := provider.GetK8sContexts(token, strconv.Itoa(page), strconv.Itoa(pageSize), "", "", status, true)
		if err != nil {
			return nil, err
		}
		var result MesheryK8sContextPage
		if err := json.Unmarshal(data, &result); err != nil {
			return nil, err
		}
		// Changing totals or repeated IDs show that offset pagination shifted.
		// A stable count still cannot guarantee a transactional snapshot.
		if page == 0 {
			expectedTotal = result.TotalCount
		} else if result.TotalCount != expectedTotal {
			return nil, fmt.Errorf("kubernetes context count changed during pagination")
		}
		for _, item := range result.Contexts {
			if item == nil || item.ID == "" {
				return nil, fmt.Errorf("invalid Kubernetes context in snapshot")
			}
			if _, exists := seen[item.ID]; exists {
				return nil, fmt.Errorf("duplicate Kubernetes context in snapshot")
			}
			seen[item.ID] = struct{}{}
		}
		contexts = append(contexts, result.Contexts...)
		if len(contexts) > expectedTotal {
			return nil, fmt.Errorf("inconsistent Kubernetes context count")
		}
		if len(contexts) == expectedTotal {
			return contexts, nil
		}
		if len(result.Contexts) == 0 {
			return nil, fmt.Errorf("incomplete Kubernetes context list")
		}
	}
}

// loadContextsForStatusDeletion retains the target even if its stored status
// is already deleted, but excludes other previously deleted connections.
// Unlike hard deletion, a status update leaves their context rows in storage.
func loadContextsForStatusDeletion(provider interface {
	GetK8sContexts(token, page, pageSize, search, order, status string, withCredentials bool) ([]byte, error)
}, token string, targetID core.Uuid) ([]*K8sContext, error) {
	contexts, err := LoadContextSnapshotByStatus(provider, token, "")
	if err != nil {
		return nil, err
	}
	deleted, err := LoadContextSnapshotByStatus(provider, token, string(connections.DELETED))
	if err != nil {
		return nil, err
	}
	deletedIDs := make(map[string]struct{}, len(deleted))
	for _, item := range deleted {
		deletedIDs[item.ID] = struct{}{}
	}
	retained := make([]*K8sContext, 0, len(contexts))
	for _, item := range contexts {
		_, alreadyDeleted := deletedIDs[item.ID]
		isTarget := uuid.FromStringOrNil(item.ConnectionID) == targetID || uuid.FromStringOrNil(item.ID) == targetID
		if !alreadyDeleted || isTarget {
			retained = append(retained, item)
		}
	}
	return retained, nil
}
