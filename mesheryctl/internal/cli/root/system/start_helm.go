package system

import (
	"github.com/meshery/meshery/mesheryctl/pkg/utils"
	meshkitkube "github.com/meshery/meshkit/utils/kubernetes"
)

type helmChartClient interface {
	ApplyHelmChart(meshkitkube.ApplyHelmChartConfig) error
	InstallHelmChartOnce(meshkitkube.ApplyHelmChartConfig, func() bool) (meshkitkube.HelmInstallOutcome, error)
}

// Real installs preserve existing deployed releases. Explicit updates, uninstalls
// and dry runs retain their existing behavior.
func applyHelmChartForAction(client helmChartClient, cfg meshkitkube.ApplyHelmChartConfig) error {
	if cfg.Action != meshkitkube.INSTALL || cfg.DryRun {
		return client.ApplyHelmChart(cfg)
	}
	outcome, err := client.InstallHelmChartOnce(cfg, nil)
	if err != nil {
		return err
	}
	if outcome == meshkitkube.HelmAlreadyInstalledOtherVersion {
		utils.Log.Warnf("Helm release %q in namespace %q is already deployed with a different chart version; leaving it unchanged. Use mesheryctl system update to upgrade.", cfg.ReleaseName, cfg.Namespace)
	}
	return nil
}
