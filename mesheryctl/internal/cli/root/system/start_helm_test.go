package system

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/meshery/meshery/mesheryctl/internal/cli/root/config"
	"github.com/meshery/meshery/mesheryctl/pkg/utils"
	meshkitkube "github.com/meshery/meshkit/utils/kubernetes"
)

type startHelmClient struct {
	installs, applies []meshkitkube.ApplyHelmChartConfig
	deployed          map[string]bool
	newlyInstalled    []string
	failures          map[string]error
	otherVersion      map[string]bool
	provided          bool
}

func (c *startHelmClient) ApplyHelmChart(cfg meshkitkube.ApplyHelmChartConfig) error {
	c.applies = append(c.applies, cfg)
	return c.failures[cfg.ReleaseName]
}

func (c *startHelmClient) InstallHelmChartOnce(cfg meshkitkube.ApplyHelmChartConfig, provided func() bool) (meshkitkube.HelmInstallOutcome, error) {
	c.installs = append(c.installs, cfg)
	c.provided = c.provided || provided != nil
	if err := c.failures[cfg.ReleaseName]; err != nil {
		return meshkitkube.HelmInstalled, err
	}
	if c.deployed[cfg.ReleaseName] {
		if c.otherVersion[cfg.ReleaseName] {
			return meshkitkube.HelmAlreadyInstalledOtherVersion, nil
		}
		return meshkitkube.HelmAlreadyInstalled, nil
	}
	c.deployed[cfg.ReleaseName] = true
	c.newlyInstalled = append(c.newlyInstalled, cfg.ReleaseName)
	return meshkitkube.HelmInstalled, nil
}

func TestApplyHelmChartsPreservesExistingReleases(t *testing.T) {
	for _, tc := range []struct {
		name     string
		existing []string
		want     []string
	}{
		{name: "fresh", want: []string{"meshery", "meshery-operator"}},
		{name: "existing server", existing: []string{"meshery"}, want: []string{"meshery-operator"}},
		{name: "existing operator", existing: []string{"meshery-operator"}, want: []string{"meshery"}},
		{name: "both deployed", existing: []string{"meshery", "meshery-operator"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &startHelmClient{deployed: map[string]bool{}}
			for _, name := range tc.existing {
				c.deployed[name] = true
			}
			ctx := &config.Context{Platform: "kubernetes", Channel: "stable", Version: "latest"}
			for i := 0; i < 2; i++ {
				if err := applyHelmChartsWithClient(c, ctx, "latest", false, meshkitkube.INSTALL, "", ""); err != nil {
					t.Fatal(err)
				}
			}
			if !reflect.DeepEqual(c.newlyInstalled, tc.want) {
				t.Fatalf("installed %v, want %v", c.newlyInstalled, tc.want)
			}
			if len(c.applies) != 0 || len(c.installs) != 4 || c.provided {
				t.Fatalf("unexpected dispatch: installs=%d applies=%d provided=%v", len(c.installs), len(c.applies), c.provided)
			}
			for i, cfg := range c.installs {
				wantName := []string{"meshery", "meshery-operator"}[i%2]
				if cfg.ReleaseName != wantName || cfg.Namespace != utils.MesheryNamespace || cfg.Action != meshkitkube.INSTALL || cfg.DryRun || !cfg.CreateNamespace {
					t.Fatalf("unexpected install config: %+v", cfg)
				}
			}
		})
	}
}

func TestApplyHelmChartsPreservesDifferentVersion(t *testing.T) {
	for _, existing := range []string{"meshery", "meshery-operator"} {
		t.Run(existing, func(t *testing.T) {
			previousLog := utils.Log
			logs := utils.SetupMeshkitLoggerTesting(t, false)
			t.Cleanup(func() { utils.Log = previousLog })
			c := &startHelmClient{
				deployed:     map[string]bool{existing: true},
				otherVersion: map[string]bool{existing: true},
			}
			ctx := &config.Context{Platform: "kubernetes", Channel: "stable", Version: "latest"}
			if err := applyHelmChartsWithClient(c, ctx, "1.0.6", false, meshkitkube.INSTALL, "", ""); err != nil {
				t.Fatal(err)
			}
			missing := "meshery"
			if existing == missing {
				missing = "meshery-operator"
			}
			if !strings.Contains(logs.String(), existing) || !strings.Contains(logs.String(), "leaving it unchanged") || !strings.Contains(logs.String(), "mesheryctl system update") {
				t.Fatalf("expected release preservation warning, got %q", logs.String())
			}
			if !reflect.DeepEqual(c.newlyInstalled, []string{missing}) {
				t.Fatalf("unexpected new installs: %v", c.newlyInstalled)
			}
			if len(c.applies) != 0 || len(c.installs) != 2 {
				t.Fatalf("unexpected dispatch: %+v", c)
			}
			for _, cfg := range c.installs {
				if cfg.ChartLocation.Version != "1.0.6" || cfg.Action != meshkitkube.INSTALL {
					t.Fatalf("unexpected config: %+v", cfg)
				}
			}
		})
	}
}

func TestApplyHelmChartsPreservesOtherActions(t *testing.T) {
	for _, tc := range []struct {
		name string
		act  meshkitkube.HelmChartAction
		dry  bool
	}{
		{"dry run", meshkitkube.INSTALL, true},
		{"upgrade", meshkitkube.UPGRADE, false},
		{"uninstall", meshkitkube.UNINSTALL, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &startHelmClient{}
			ctx := &config.Context{Platform: "kubernetes", Channel: "stable", Version: "latest"}
			if err := applyHelmChartsWithClient(c, ctx, "latest", tc.dry, tc.act, "", ""); err != nil {
				t.Fatal(err)
			}
			if len(c.applies) != 2 || len(c.installs) != 0 {
				t.Fatalf("unexpected dispatch: applies=%d installs=%d", len(c.applies), len(c.installs))
			}
			for _, cfg := range c.applies {
				if cfg.Action != tc.act || cfg.DryRun != tc.dry {
					t.Fatalf("unexpected action config: %+v", cfg)
				}
			}
		})
	}
}

func TestApplyHelmChartsInstallFailure(t *testing.T) {
	for _, tc := range []struct {
		name     string
		failures map[string]error
		want     []string
	}{
		{"server", map[string]error{"meshery": errors.New("server denied")}, []string{"server denied"}},
		{"operator", map[string]error{"meshery-operator": errors.New("operator pending")}, []string{"operator pending"}},
		{"both", map[string]error{"meshery": errors.New("server denied"), "meshery-operator": errors.New("operator pending")}, []string{"server denied", "operator pending"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &startHelmClient{deployed: map[string]bool{}, failures: tc.failures}
			ctx := &config.Context{Platform: "kubernetes", Channel: "stable", Version: "latest"}
			err := applyHelmChartsWithClient(c, ctx, "latest", false, meshkitkube.INSTALL, "", "")
			if err == nil {
				t.Fatal("expected install error")
			}
			for _, part := range tc.want {
				if !strings.Contains(err.Error(), part) {
					t.Fatalf("error %v missing %q", err, part)
				}
			}
			if len(c.installs) != 2 || len(c.applies) != 0 {
				t.Fatalf("unexpected dispatch: %+v", c)
			}
		})
	}
}
