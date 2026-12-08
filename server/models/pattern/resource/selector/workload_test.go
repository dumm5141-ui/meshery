package selector

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/meshery/meshkit/database"
	"github.com/meshery/meshkit/models/meshmodel/registry"
	regv1beta1 "github.com/meshery/meshkit/models/meshmodel/registry/v1beta1"
)

func TestGetDefinitionRegistryErrors(t *testing.T) {
	db, err := database.New(database.Options{Engine: database.SQLITE, Filename: filepath.Join(t.TempDir(), "registry.db")})
	if err != nil {
		t.Fatalf("open registry database: %v", err)
	}
	sqlDB, err := db.DB.DB()
	if err != nil {
		t.Fatalf("get SQL database: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	rm, err := registry.NewRegistryManager(&db)
	if err != nil {
		t.Fatalf("initialize registry: %v", err)
	}
	s := New(rm)
	const notFound = "could not find component with name: Deployment, model: kubernetes, apiVersion: v1"
	_, err = s.GetDefinition("Deployment", "v1.0.0", "kubernetes", "v1", false)
	if err == nil || err.Error() != notFound {
		t.Fatalf("empty registry: expected %q, got %v", notFound, err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatalf("close SQL database: %v", err)
	}
	_, _, _, registryErr := rm.GetEntities(&regv1beta1.ComponentFilter{Name: "Deployment", ModelName: "kubernetes", APIVersion: "v1"})
	if registryErr == nil {
		t.Fatal("expected registry query to fail after database closure")
	}
	_, err = s.GetDefinition("Deployment", "v1.0.0", "kubernetes", "v1", false)
	cause := errors.Unwrap(err)
	if cause == nil || cause.Error() != registryErr.Error() {
		t.Fatalf("expected wrapped registry error %v, got %v", registryErr, err)
	}
	if !strings.Contains(err.Error(), "Deployment") || !strings.Contains(err.Error(), "kubernetes") {
		t.Fatalf("lookup context missing from error: %v", err)
	}
}
