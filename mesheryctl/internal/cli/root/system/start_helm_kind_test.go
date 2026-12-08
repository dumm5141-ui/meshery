// Fork-only integration diagnostic. Place alongside start_helm.go in
// mesheryctl/internal/cli/root/system and run only in a disposable Kind cluster.
package system

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/meshery/meshery/mesheryctl/internal/cli/root/config"
	"github.com/meshery/meshery/mesheryctl/pkg/utils"
	meshkitkube "github.com/meshery/meshkit/utils/kubernetes"
)

// Substitute minimal local charts and a disposable namespace, but exercise the
// candidate's real routing and MeshKit's actual Helm storage/installation code.
type helmKindFixtureClient struct {
	t             *testing.T
	client        *meshkitkube.Client
	namespace     string
	charts        map[string]string
	legacyInstall bool
}

func (c helmKindFixtureClient) fixture(cfg meshkitkube.ApplyHelmChartConfig) meshkitkube.ApplyHelmChartConfig {
	c.t.Helper()
	if cfg.Namespace != utils.MesheryNamespace || cfg.Action != meshkitkube.INSTALL || cfg.DryRun {
		c.t.Fatalf("unexpected production config: %+v", cfg)
	}
	p, ok := c.charts[cfg.ReleaseName]
	if !ok {
		c.t.Fatalf("unexpected release: %s", cfg.ReleaseName)
	}
	cfg.Namespace = c.namespace
	cfg.LocalPath = p
	return cfg
}

func (c helmKindFixtureClient) ApplyHelmChart(cfg meshkitkube.ApplyHelmChartConfig) error {
	return c.client.ApplyHelmChart(c.fixture(cfg))
}

func (c helmKindFixtureClient) InstallHelmChartOnce(cfg meshkitkube.ApplyHelmChartConfig, provided func() bool) (meshkitkube.HelmInstallOutcome, error) {
	// The baseline sends exactly the same config to the original MeshKit install API.
	if c.legacyInstall {
		return meshkitkube.HelmInstalled, c.client.ApplyHelmChart(c.fixture(cfg))
	}
	return c.client.InstallHelmChartOnce(c.fixture(cfg), provided)
}

func helmKindWrite(t *testing.T, path, value string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
}

func helmKindChart(t *testing.T, name, version string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "templates"), 0700); err != nil {
		t.Fatal(err)
	}
	helmKindWrite(t, filepath.Join(dir, "Chart.yaml"), fmt.Sprintf("apiVersion: v2\nname: %s\nversion: %s\n", name, version))
	helmKindWrite(t, filepath.Join(dir, "values.yaml"), "marker: default\n")
	helmKindWrite(t, filepath.Join(dir, "templates", "resources.yaml"), `apiVersion: v1
kind: ServiceAccount
metadata:
  name: {{ if eq .Release.Name "meshery" }}meshery-server{{ else }}{{ .Release.Name }}{{ end }}
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: {{ .Release.Name }}-marker
data:
  marker: {{ .Values.marker | quote }}
`)
	return dir
}

func TestApplyHelmChartsKindReleasePreservation(t *testing.T) {
	if os.Getenv("MESHERY_4777_DISPOSABLE_KIND") != "1" {
		t.Skip("requires explicit disposable Kind opt-in")
	}
	// Never read the user's active kubeconfig. Fetch the named local Kind
	// cluster's own config, and pass it explicitly to every subprocess.
	const cluster = "meshery-4777"
	out, err := exec.Command("kind", "get", "kubeconfig", "--name", cluster).Output()
	if err != nil {
		t.Fatalf("disposable Kind kubeconfig unavailable: %v", err)
	}
	kubeconfig := filepath.Join(t.TempDir(), "kubeconfig")
	helmKindWrite(t, kubeconfig, string(out))
	t.Setenv("KUBECONFIG", kubeconfig)
	t.Setenv("HELM_DRIVER", "secret")
	client, err := meshkitkube.New(out)
	if err != nil {
		t.Fatal(err)
	}
	command := func(t *testing.T, executable string, args ...string) string {
		t.Helper()
		output, err := exec.Command(executable, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v failed: %v\n%s", executable, args, err, output)
		}
		return string(output)
	}
	if got := strings.TrimSpace(command(t, "kubectl", "--kubeconfig", kubeconfig, "config", "current-context")); got != "kind-"+cluster {
		t.Fatalf("unexpected Kind context: %q", got)
	}
	for _, tc := range []struct {
		name     string
		existing []string
	}{
		{"fresh", nil},
		{"server", []string{"meshery"}},
		{"operator", []string{"meshery-operator"}},
		{"both", []string{"meshery", "meshery-operator"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			previousLog := utils.Log
			utils.SetupMeshkitLoggerTesting(t, false)
			t.Cleanup(func() { utils.Log = previousLog })
			var suffix [8]byte
			if _, err := rand.Read(suffix[:]); err != nil {
				t.Fatal(err)
			}
			ns := fmt.Sprintf("meshery-4777-%x", suffix)
			// Creation must succeed before registering cleanup: never delete a
			// pre-existing namespace, even in the explicitly selected cluster.
			command(t, "kubectl", "--kubeconfig", kubeconfig, "create", "namespace", ns)
			t.Cleanup(func() {
				command(t, "kubectl", "--kubeconfig", kubeconfig, "delete", "namespace", ns, "--wait=true", "--timeout=90s")
			})
			helm := func(args ...string) string {
				return command(t, "helm", append([]string{"--kubeconfig", kubeconfig, "--namespace", ns}, args...)...)
			}
			type releaseState struct{ history, values, manifest, uid string }
			snapshot := func(name string) releaseState {
				account := name
				if name == "meshery" {
					account = "meshery-server"
				}
				var serviceAccount struct {
					Metadata struct {
						UID         string            `json:"uid"`
						Labels      map[string]string `json:"labels"`
						Annotations map[string]string `json:"annotations"`
					} `json:"metadata"`
				}
				raw := command(t, "kubectl", "--kubeconfig", kubeconfig, "-n", ns, "get", "serviceaccount", account, "-o", "json")
				if err := json.Unmarshal([]byte(raw), &serviceAccount); err != nil {
					t.Fatalf("decode %s ServiceAccount: %v", account, err)
				}
				meta := serviceAccount.Metadata
				if meta.Labels["app.kubernetes.io/managed-by"] != "Helm" ||
					meta.Annotations["meta.helm.sh/release-name"] != name ||
					meta.Annotations["meta.helm.sh/release-namespace"] != ns {
					t.Fatalf("ServiceAccount %s ownership does not match release %s/%s: %s", account, ns, name, raw)
				}
				return releaseState{
					history:  helm("history", name, "-o", "json"),
					values:   helm("get", "values", name, "-o", "json"),
					manifest: helm("get", "manifest", name),
					uid:      meta.UID,
				}
			}
			published := os.Getenv("MESHERY_4777_PUBLISHED_CHART_DIR")
			charts := map[string]string{}
			for _, name := range []string{"meshery", "meshery-operator"} {
				if published == "" {
					charts[name] = helmKindChart(t, name, "0.2.0")
				} else {
					charts[name] = filepath.Join(published, name+".tgz")
					if _, err := os.Stat(charts[name]); err != nil {
						t.Fatal(err)
					}
				}
			}
			before := map[string]releaseState{}
			for _, name := range tc.existing {
				if published == "" {
					helm("install", name, helmKindChart(t, name, "0.1.0"), "--set-string", "marker=keep-existing")
				} else {
					helm("install", name, charts[name])
				}
				before[name] = snapshot(name)
			}
			legacy := os.Getenv("MESHERY_4777_LEGACY_INSTALL") == "1"
			fixture := helmKindFixtureClient{t: t, client: client, namespace: ns, charts: charts, legacyInstall: legacy}
			ctx := &config.Context{Platform: "kubernetes", Channel: "stable", Version: "latest"}
			if legacy {
				if published == "" || tc.name != "operator" {
					t.Fatal("legacy comparison requires published charts and the operator-only scenario")
				}
				err := applyHelmChartsWithClient(fixture, ctx, "latest", false, meshkitkube.INSTALL, "", "")
				if err == nil || !strings.Contains(err.Error(), "failed for Meshery Operator") || !strings.Contains(err.Error(), "cannot re-use a name that is still in use") {
					t.Fatalf("expected original same-release installation failure, got %v", err)
				}
				t.Logf("original install API returned expected error: %v", err)
				if got := snapshot("meshery-operator"); got != before["meshery-operator"] {
					t.Fatal("original route modified the standalone operator")
				}
				// The server succeeded: this is not the historic cross-release ownership collision.
				got := snapshot("meshery")
				var history []struct {
					Revision int    `json:"revision"`
					Status   string `json:"status"`
				}
				if err := json.Unmarshal([]byte(got.history), &history); err != nil || len(history) != 1 || history[0].Revision != 1 || history[0].Status != "deployed" || got.uid == "" {
					t.Fatalf("original route did not install the server independently: %s, %v", got.history, err)
				}
				return
			}
			for i := 0; i < 2; i++ {
				if err := applyHelmChartsWithClient(fixture, ctx, "latest", false, meshkitkube.INSTALL, "", ""); err != nil {
					t.Fatalf("start %d: %v", i+1, err)
				}
				for _, name := range []string{"meshery", "meshery-operator"} {
					got := snapshot(name)
					var history []struct {
						Revision int    `json:"revision"`
						Status   string `json:"status"`
					}
					if err := json.Unmarshal([]byte(got.history), &history); err != nil {
						t.Fatalf("decode %s history: %v", name, err)
					}
					if len(history) != 1 || history[0].Revision != 1 || history[0].Status != "deployed" {
						t.Fatalf("expected exactly one deployed revision for %s: %s", name, got.history)
					}
					if got.uid == "" {
						t.Fatalf("missing service account UID: %s", name)
					}
					if want, exists := before[name]; exists {
						if got != want {
							t.Errorf("release or ServiceAccount changed: %s (start %d)", name, i+1)
						}
					} else {
						before[name] = got
					}
				}
			}
		})
	}
}
