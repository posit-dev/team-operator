package core

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/posit-dev/team-operator/api/core/v1beta1"
	"github.com/posit-dev/team-operator/api/keycloak/v2alpha1"
	"github.com/posit-dev/team-operator/api/localtest"
	"github.com/posit-dev/team-operator/api/product"
	"github.com/posit-dev/team-operator/internal/status"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/traefik/traefik/v3/pkg/provider/kubernetes/crd/traefikio/v1alpha1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	secretsstorev1 "sigs.k8s.io/secrets-store-csi-driver/apis/v1"
)

func loadSchemes(scheme *runtime.Scheme) {
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))

	utilruntime.Must(v1beta1.AddToScheme(scheme))

	// IMPORTANT: register schemes for other CRDs we need to create
	// secret store
	utilruntime.Must(secretsstorev1.AddToScheme(scheme))
	// traefik
	utilruntime.Must(v1alpha1.AddToScheme(scheme))
	// keycloak
	utilruntime.Must(v2alpha1.AddToScheme(scheme))
}

// runFakeSiteReconciler uses a FakeClient to run the SiteReconciler in a "fake" capacity. (i.e. no actual server API)
func runFakeSiteReconciler(t *testing.T, namespace, name string, site *v1beta1.Site) (client.WithWatch, ctrl.Result, error) {
	fakeClient := localtest.FakeTestEnv{}
	cli, scheme, log := fakeClient.Start(loadSchemes)
	rec := SiteReconciler{
		Client: cli,
		Scheme: scheme,
		Log:    log,
	}

	req := ctrl.Request{
		NamespacedName: types.NamespacedName{
			Namespace: namespace,
			Name:      name,
		},
	}

	res, err := rec.reconcileResources(context.TODO(), req, site)

	return cli, res, err
}

func TestSiteReconcileWithoutError(t *testing.T) {
	r := require.New(t)
	localTestEnv := localtest.LocalTestEnv{}
	cli, cliScheme, log, err := localTestEnv.Start(loadSchemes)

	t.Cleanup(func() {
		r.NoError(localTestEnv.Stop())
	})

	r.NoError(err)

	rec := SiteReconciler{
		Client: cli,
		Scheme: cliScheme,
		Log:    log,
	}

	site := defaultSite("no-error-site")
	req := ctrl.Request{
		NamespacedName: types.NamespacedName{
			Namespace: "posit-team",
			Name:      "test-name",
		},
	}
	res, err := rec.reconcileResources(context.TODO(), req, site)
	if err != nil {
		t.Logf("Result: %v", res)
	}
	r.NoError(err)
}

func TestSiteDatabaseUrl(t *testing.T) {
	_, _, err := runFakeSiteReconciler(t, "posit-team", "no-database", &v1beta1.Site{})
	// should have an error and no resources
	assert.ErrorContains(t, err, "database connection")
	//assert.Len(t, client.Resources, 0)
}

func defaultSite(name string) *v1beta1.Site {
	return &v1beta1.Site{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Site",
			APIVersion: "v1beta1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "posit-team",
			UID:       "example-uid",
		},
		Spec: v1beta1.SiteSpec{
			WorkloadSecret: v1beta1.SecretConfig{
				VaultName: "workload-vault",
				Type:      product.SiteSecretTest,
			},
			MainDatabaseCredentialSecret: v1beta1.SecretConfig{
				VaultName: "test-vault",
				Type:      product.SiteSecretTest,
			},
			Flightdeck: v1beta1.InternalFlightdeckSpec{
				Image: "test-image",
			},
			DropDatabaseOnTeardown: false,
			Debug:                  false,
			LogFormat:              "",
			NetworkTrust:           v1beta1.NetworkTrustSameSite,
		},
	}
}

func TestSiteReconciler_DefaultSessionServiceAccount(t *testing.T) {
	siteName := "session-sa"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)

	assert.Equal(t, "session-sa-workbench-session", testWorkbench.Spec.SessionConfig.Pod.ServiceAccountName)

	testConnect := getConnect(t, cli, siteNamespace, siteName)

	assert.Equal(t, "session-sa-connect-session", testConnect.Spec.SessionConfig.Pod.ServiceAccountName)
}

func TestSiteReconciler_CustomSessionServiceAccount(t *testing.T) {
	siteName := "session-sa"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	site.Spec.Workbench.ExperimentalFeatures = &v1beta1.InternalWorkbenchExperimentalFeatures{
		SessionServiceAccountName: "test-sa",
	}
	site.Spec.Connect.ExperimentalFeatures = &v1beta1.InternalConnectExperimentalFeatures{
		SessionServiceAccountName: "test-sa",
	}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)

	assert.Equal(t, "test-sa", testWorkbench.Spec.SessionConfig.Pod.ServiceAccountName)

	testConnect := getConnect(t, cli, siteNamespace, siteName)

	assert.Equal(t, "test-sa", testConnect.Spec.SessionConfig.Pod.ServiceAccountName)
}

func TestSiteReconciler_ReadinessProbePath(t *testing.T) {
	t.Run("not_set_omits_override", func(t *testing.T) {
		siteName := "probe-default"
		siteNamespace := "posit-team"
		site := defaultSite(siteName)

		cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
		assert.Nil(t, err)

		testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)
		assert.Nil(t, testWorkbench.Spec.ReadinessProbePath)
	})

	t.Run("override_propagates", func(t *testing.T) {
		siteName := "probe-override"
		siteNamespace := "posit-team"
		site := defaultSite(siteName)
		path := "/custom-probe"
		site.Spec.Workbench.ExperimentalFeatures = &v1beta1.InternalWorkbenchExperimentalFeatures{
			ReadinessProbePath: &path,
		}

		cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
		assert.Nil(t, err)

		testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)
		require.NotNil(t, testWorkbench.Spec.ReadinessProbePath)
		assert.Equal(t, "/custom-probe", *testWorkbench.Spec.ReadinessProbePath)
	})
}

func TestSiteReconciler_LauncherSessionsProxyTimeout(t *testing.T) {
	t.Run("default_is_two", func(t *testing.T) {
		siteName := "proxy-timeout-default"
		siteNamespace := "posit-team"
		site := defaultSite(siteName)

		cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
		assert.Nil(t, err)

		testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)
		require.NotNil(t, testWorkbench.Spec.Config.RServer)
		assert.Equal(t, 2, testWorkbench.Spec.Config.RServer.LauncherSessionsProxyTimeoutSeconds)
	})

	t.Run("override_propagates", func(t *testing.T) {
		siteName := "proxy-timeout-override"
		siteNamespace := "posit-team"
		site := defaultSite(siteName)
		site.Spec.Workbench.ExperimentalFeatures = &v1beta1.InternalWorkbenchExperimentalFeatures{
			LauncherSessionsProxyTimeoutSeconds: ptr.To(45),
		}

		cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
		assert.Nil(t, err)

		testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)
		require.NotNil(t, testWorkbench.Spec.Config.RServer)
		assert.Equal(t, 45, testWorkbench.Spec.Config.RServer.LauncherSessionsProxyTimeoutSeconds)
	})
}

func TestSiteReconciler_ConnectServerSessionEnv(t *testing.T) {
	siteNamespace := "posit-team"
	envValue := func(env []corev1.EnvVar, name string) (string, int) {
		n, v := 0, ""
		for _, e := range env {
			if e.Name == name {
				n++
				v = e.Value
			}
		}
		return v, n
	}

	t.Run("injected_when_connect_enabled", func(t *testing.T) {
		site := defaultSite("connect-server-default")
		site.Spec.Domain = "example.com"
		site.Spec.Connect.DomainPrefix = "connect"

		cli, _, err := runFakeSiteReconciler(t, siteNamespace, site.Name, site)
		require.NoError(t, err)

		wb := getWorkbench(t, cli, siteNamespace, site.Name)
		v, n := envValue(wb.Spec.SessionConfig.Pod.Env, "CONNECT_SERVER")
		assert.Equal(t, 1, n)
		assert.Equal(t, "https://connect.example.com", v)
	})

	t.Run("user_value_wins", func(t *testing.T) {
		site := defaultSite("connect-server-user")
		site.Spec.Domain = "example.com"
		site.Spec.Connect.DomainPrefix = "connect"
		site.Spec.Workbench.ExperimentalFeatures = &v1beta1.InternalWorkbenchExperimentalFeatures{
			SessionEnvVars: []corev1.EnvVar{{Name: "CONNECT_SERVER", Value: "https://custom.example.org"}},
		}

		cli, _, err := runFakeSiteReconciler(t, siteNamespace, site.Name, site)
		require.NoError(t, err)

		wb := getWorkbench(t, cli, siteNamespace, site.Name)
		v, n := envValue(wb.Spec.SessionConfig.Pod.Env, "CONNECT_SERVER")
		assert.Equal(t, 1, n)
		assert.Equal(t, "https://custom.example.org", v)
	})

	t.Run("absent_when_connect_disabled", func(t *testing.T) {
		site := defaultSite("connect-server-disabled")
		site.Spec.Connect.Enabled = ptr.To(false)

		cli, _, err := runFakeSiteReconciler(t, siteNamespace, site.Name, site)
		require.NoError(t, err)

		wb := getWorkbench(t, cli, siteNamespace, site.Name)
		_, n := envValue(wb.Spec.SessionConfig.Pod.Env, "CONNECT_SERVER")
		assert.Equal(t, 0, n)
	})
}

func TestSiteReconciler_WorkbenchRServerSettings(t *testing.T) {
	siteNamespace := "posit-team"

	t.Run("defaults", func(t *testing.T) {
		site := defaultSite("rserver-defaults")
		site.Spec.Domain = "example.com"
		site.Spec.Workbench.Image = "workbench:1.0"

		cli, _, err := runFakeSiteReconciler(t, siteNamespace, site.Name, site)
		require.NoError(t, err)

		wb := getWorkbench(t, cli, siteNamespace, site.Name)
		rs := wb.Spec.Config.RServer
		require.NotNil(t, rs)
		assert.Equal(t, "workbench:1.0", rs.LauncherSessionsContainerImage)
		assert.Equal(t, "https://packagemanager.example.com", rs.PositPackageManagerUrl)
		assert.Empty(t, rs.RsessionWhichR)
	})

	t.Run("session_image_label_stripped", func(t *testing.T) {
		site := defaultSite("rserver-image-label")
		site.Spec.Workbench.DefaultSessionImage = "registry.io/session:1.2::Friendly Name"

		cli, _, err := runFakeSiteReconciler(t, siteNamespace, site.Name, site)
		require.NoError(t, err)

		wb := getWorkbench(t, cli, siteNamespace, site.Name)
		assert.Equal(t, "registry.io/session:1.2", wb.Spec.Config.RServer.LauncherSessionsContainerImage)
	})

	t.Run("rsession_which", func(t *testing.T) {
		site := defaultSite("rserver-rsession-which")
		site.Spec.Workbench.RSessionWhich = "/opt/R/4.4.1/bin/R"

		cli, _, err := runFakeSiteReconciler(t, siteNamespace, site.Name, site)
		require.NoError(t, err)

		wb := getWorkbench(t, cli, siteNamespace, site.Name)
		assert.Equal(t, "/opt/R/4.4.1/bin/R", wb.Spec.Config.RServer.RsessionWhichR)
		assert.Contains(t, wb.Spec.Config.WorkbenchIniConfig.GenerateConfigMap()["rserver.conf"], "\nrsession-which-r=/opt/R/4.4.1/bin/R\n")
	})
}

// TestSiteReconciler_WorkbenchPackageRepos checks that the operator never writes both posit-package-manager-url and a
// CRAN entry, and that repository settings from the Site win.
func TestSiteReconciler_WorkbenchPackageRepos(t *testing.T) {
	const ppm = "posit-package-manager-url=https://packagemanager.example.com\n"
	const cran = "CRAN=https://packagemanager.example.com/cran/__linux__/jammy/latest\n"
	tests := []struct {
		name        string
		mutate      func(*v1beta1.Site)
		wantPpm     string // the only posit-package-manager-url line, or "" for none
		wantRepos   string // full repos.conf content, or "" for no file
		wantSession string // must be in rsession.conf
	}{
		{name: "default", mutate: func(*v1beta1.Site) {}, wantPpm: ppm},
		{name: "package-manager-disabled", mutate: func(s *v1beta1.Site) { s.Spec.PackageManager.Enabled = ptr.To(false) }},
		{
			name:      "package-manager-url",
			mutate:    func(s *v1beta1.Site) { s.Spec.PackageManagerUrl = "https://pm.other.org/cran/__linux__/noble/latest" },
			wantRepos: "CRAN=https://pm.other.org/cran/__linux__/noble/latest\n",
		},
		{
			name: "rserver-additional-config",
			mutate: func(s *v1beta1.Site) {
				s.Spec.Workbench.AdditionalConfigs = map[string]string{"rserver.conf": "posit-package-manager-url=https://pm.other.org\n"}
			},
			wantPpm: "posit-package-manager-url=https://pm.other.org\n",
		},
		{
			name: "rserver-additional-config-and-package-manager-url",
			mutate: func(s *v1beta1.Site) {
				s.Spec.PackageManagerUrl = "https://pm.example.net/cran/latest"
				s.Spec.Workbench.AdditionalConfigs = map[string]string{"rserver.conf": "posit-package-manager-url=https://pm.other.org\n"}
			},
			wantPpm: "posit-package-manager-url=https://pm.other.org\n",
		},
		{
			name: "repos-conf-with-cran",
			mutate: func(s *v1beta1.Site) {
				s.Spec.Workbench.AdditionalSessionConfigs = map[string]string{"repos.conf": "CRAN=https://cran.example.org\n"}
			},
			wantRepos: "CRAN=https://cran.example.org\n",
		},
		{
			name: "repos-conf-without-cran",
			mutate: func(s *v1beta1.Site) {
				s.Spec.Workbench.AdditionalSessionConfigs = map[string]string{"repos.conf": "Internal=https://r.example.org\n"}
			},
			wantRepos: cran + "Internal=https://r.example.org\n",
		},
		{
			name: "r-cran-repos",
			mutate: func(s *v1beta1.Site) {
				s.Spec.Workbench.AdditionalSessionConfigs = map[string]string{"rsession.conf": "r-cran-repos=https://cran.example.org\n"}
			},
			wantSession: "r-cran-repos=https://cran.example.org\n",
		},
		{
			name: "r-cran-repos-and-package-manager-url",
			mutate: func(s *v1beta1.Site) {
				s.Spec.PackageManagerUrl = "https://pm.example.net/cran/latest"
				s.Spec.Workbench.AdditionalSessionConfigs = map[string]string{"rsession.conf": "r-cran-repos=https://cran.example.org\n"}
			},
			wantSession: "r-cran-repos=https://cran.example.org\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			site := defaultSite("repos-" + tt.name)
			site.Spec.Domain = "example.com"
			tt.mutate(site)

			cli, _, err := runFakeSiteReconciler(t, "posit-team", site.Name, site)
			require.NoError(t, err)

			cfg := getWorkbench(t, cli, "posit-team", site.Name).Spec.Config
			rserver := cfg.WorkbenchIniConfig.GenerateConfigMap()["rserver.conf"]
			if tt.wantPpm == "" {
				assert.NotContains(t, rserver, "posit-package-manager-url")
			} else {
				assert.Contains(t, rserver, tt.wantPpm)
				assert.Equal(t, 1, strings.Count(rserver, "posit-package-manager-url"))
			}
			session := cfg.WorkbenchSessionIniConfig.GenerateConfigMap()
			assert.Equal(t, tt.wantRepos, session["repos.conf"])
			assert.Contains(t, session["rsession.conf"], tt.wantSession)
		})
	}
}

// TestSiteReconciler_OmittedProductBlocksUseDefaultPrefixes covers a Site without connect, workbench or packageManager
// blocks: the API server applies no domainPrefix default there.
func TestSiteReconciler_OmittedProductBlocksUseDefaultPrefixes(t *testing.T) {
	site := defaultSite("omitted-products")
	site.Spec.Domain = "example.com"
	site.Spec.Connect = v1beta1.InternalConnectSpec{}
	site.Spec.Workbench = v1beta1.InternalWorkbenchSpec{}
	site.Spec.PackageManager = v1beta1.InternalPackageManagerSpec{}

	cli, _, err := runFakeSiteReconciler(t, "posit-team", site.Name, site)
	require.NoError(t, err)

	wb := getWorkbench(t, cli, "posit-team", site.Name)
	assert.Equal(t, "https://packagemanager.example.com", wb.Spec.Config.RServer.PositPackageManagerUrl)
	assert.Equal(t, "https://connect.example.com", wb.Spec.Config.RSession.DefaultRSConnectServer)
	assert.Contains(t, wb.Spec.SessionConfig.Pod.Env, corev1.EnvVar{Name: "CONNECT_SERVER", Value: "https://connect.example.com"})
	assert.Equal(t, "workbench.example.com", wb.Spec.Url)
	assert.Equal(t, "connect.example.com", getConnect(t, cli, "posit-team", site.Name).Spec.Url)
}

func TestSiteReconciler_SessionTimeoutKillHours(t *testing.T) {
	siteNamespace := "posit-team"
	tests := []struct {
		name                string
		site                *int
		vsCode              v1beta1.VSCodeConfig
		positron            *int
		wantVsCode, wantPos int
	}{
		{"nothing_set", nil, v1beta1.VSCodeConfig{}, nil, 0, 0},
		{"vscode_block_without_timeout", nil, v1beta1.VSCodeConfig{Enabled: 1}, nil, 1, 0},
		{"vscode_explicit_zero", nil, v1beta1.VSCodeConfig{SessionTimeoutKillHours: ptr.To(0)}, nil, 0, 0},
		{"site_fills_unset_ides", ptr.To(8), v1beta1.VSCodeConfig{Enabled: 1}, nil, 8, 8},
		{"per_ide_wins", ptr.To(8), v1beta1.VSCodeConfig{SessionTimeoutKillHours: ptr.To(2)}, ptr.To(3), 2, 3},
		{"per_ide_zero_wins", ptr.To(8), v1beta1.VSCodeConfig{SessionTimeoutKillHours: ptr.To(0)}, ptr.To(0), 0, 0},
		{"site_zero_turns_off", ptr.To(0), v1beta1.VSCodeConfig{Enabled: 1}, nil, 0, 0},
		{"per_ide_without_site", nil, v1beta1.VSCodeConfig{}, ptr.To(5), 0, 5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			site := defaultSite("timeout-" + strings.ReplaceAll(tt.name, "_", "-"))
			site.Spec.Workbench.SessionTimeoutKillHours = tt.site
			site.Spec.Workbench.VSCodeSettings = tt.vsCode
			site.Spec.Workbench.PositronSettings.SessionTimeoutKillHours = tt.positron

			cli, _, err := runFakeSiteReconciler(t, siteNamespace, site.Name, site)
			require.NoError(t, err)

			wb := getWorkbench(t, cli, siteNamespace, site.Name)
			assert.Equal(t, tt.wantVsCode, wb.Spec.Config.VsCode.SessionTimeoutKillHours)
			assert.Equal(t, tt.wantPos, wb.Spec.Config.Positron.SessionTimeoutKillHours)
		})
	}
}

func TestSiteReconciler_RStudioSessionTimeoutKillHours(t *testing.T) {
	siteNamespace := "posit-team"
	tests := []struct {
		name   string
		site   *int
		extra  string
		wantRS string
	}{
		{"unset", nil, "", ""},
		{"site_zero_turns_off", ptr.To(0), "", "0"},
		{"site_fills_rstudio", ptr.To(8), "", "8"},
		{"per_ide_in_additional_config_wins", ptr.To(8), "[Settings]\nsession-timeout-kill-hours=2\n", ""},
		{"unrelated_additional_config", ptr.To(8), "session-timeout-minutes=30\n", "8"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			site := defaultSite("rstudio-timeout-" + strings.ReplaceAll(tt.name, "_", "-"))
			site.Spec.Workbench.SessionTimeoutKillHours = tt.site
			if tt.extra != "" {
				site.Spec.Workbench.AdditionalSessionConfigs = map[string]string{"rsession.conf": tt.extra}
			}

			cli, _, err := runFakeSiteReconciler(t, siteNamespace, site.Name, site)
			require.NoError(t, err)

			wb := getWorkbench(t, cli, siteNamespace, site.Name)
			assert.Equal(t, tt.wantRS, wb.Spec.Config.RSession.SessionTimeoutKillHours)

			rendered := wb.Spec.Config.WorkbenchSessionIniConfig.GenerateConfigMap()["rsession.conf"]
			wantLines := 1
			if tt.extra == "" && tt.wantRS == "" {
				wantLines = 0
			}
			assert.Equal(t, wantLines, strings.Count(rendered, "session-timeout-kill-hours="), rendered)
		})
	}
}

func TestAdditionalConfigSetsKey(t *testing.T) {
	cfg := map[string]string{"rserver.conf": "# posit-package-manager-url=x\n; launcher-sessions-container-image=y\n\n  posit-package-manager-url = https://pm\nrsession-which-r-other=1\n"}
	assert.True(t, additionalConfigSetsKey(cfg, "rserver.conf", "posit-package-manager-url"))
	assert.False(t, additionalConfigSetsKey(cfg, "rserver.conf", "launcher-sessions-container-image"))
	assert.False(t, additionalConfigSetsKey(cfg, "rserver.conf", "rsession-which-r"))
	assert.False(t, additionalConfigSetsKey(cfg, "rsession.conf", "posit-package-manager-url"))

	sections := map[string]string{"rsession.conf": "[session-timeout-kill-hours]\n[Settings]\nsession-timeout-minutes=30\n"}
	assert.False(t, additionalConfigSetsKey(sections, "rsession.conf", "session-timeout-kill-hours"), "a [section] header is not a key")
	sections["rsession.conf"] += "[Other]\nsession-timeout-kill-hours=2\n"
	assert.True(t, additionalConfigSetsKey(sections, "rsession.conf", "session-timeout-kill-hours"))
}

// TestSiteReconciler_AdditionalConfigsNotDuplicated reproduces a Site that sets keys through additionalConfigs
// which the operator would otherwise also render: each key must appear exactly once in the final file.
func TestSiteReconciler_AdditionalConfigsNotDuplicated(t *testing.T) {
	siteNamespace := "posit-team"
	site := defaultSite("additional-configs-dedupe")
	site.Spec.Workbench.SessionTimeoutKillHours = ptr.To(8)
	site.Spec.Workbench.RSessionWhich = "/opt/R/4.4.1/bin/R"
	site.Spec.Workbench.AdditionalConfigs = map[string]string{
		"rserver.conf": "posit-package-manager-url=https://packagemanager.agave.example\nlauncher-sessions-container-image=registry.io/agave-session:1\nrsession-which-r=/opt/R/4.3.0/bin/R\n",
	}
	site.Spec.Workbench.AdditionalSessionConfigs = map[string]string{
		"rsession.conf": "session-timeout-kill-hours=2\n",
	}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, site.Name, site)
	require.NoError(t, err)

	wb := getWorkbench(t, cli, siteNamespace, site.Name)
	serverCm := wb.Spec.Config.WorkbenchIniConfig.GenerateConfigMap()
	rserver := serverCm["rserver.conf"]
	for _, key := range []string{"posit-package-manager-url", "launcher-sessions-container-image", "rsession-which-r"} {
		assert.Equal(t, 1, strings.Count(rserver, key+"="), "%s in rserver.conf:\n%s", key, rserver)
	}

	sessionCm := wb.Spec.Config.WorkbenchSessionIniConfig.GenerateConfigMap()
	assert.Equal(t, 1, strings.Count(sessionCm["rsession.conf"], "session-timeout-kill-hours="), sessionCm["rsession.conf"])
}

func TestSiteReconciler_SessionEnvVars(t *testing.T) {
	siteName := "session-env-vars"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	site.Spec.Workbench.ExperimentalFeatures = &v1beta1.InternalWorkbenchExperimentalFeatures{
		SessionEnvVars: []corev1.EnvVar{
			{
				Name:  "TEST_ENV_VAR",
				Value: "test-value",
			},
		},
		VsCodeExtensionsDir: "/some/dir",
	}
	site.Spec.Connect.ExperimentalFeatures = &v1beta1.InternalConnectExperimentalFeatures{
		SessionEnvVars: []corev1.EnvVar{
			{
				Name:  "CONNECT_ENV",
				Value: "some-value",
			},
		},
	}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)

	assert.Len(t, testWorkbench.Spec.SessionConfig.Pod.Env, 2)
	assert.Equal(t, "TEST_ENV_VAR", testWorkbench.Spec.SessionConfig.Pod.Env[0].Name)
	assert.Equal(t, "test-value", testWorkbench.Spec.SessionConfig.Pod.Env[0].Value)
	assert.Equal(t, "CONNECT_SERVER", testWorkbench.Spec.SessionConfig.Pod.Env[1].Name)
	assert.Contains(t, testWorkbench.Spec.Config.VsCode.Args, "--extensions-dir=/some/dir")
	assert.Contains(t, testWorkbench.Spec.Config.VsCode.Args, "--host=0.0.0.0")

	testConnect := getConnect(t, cli, siteNamespace, siteName)

	assert.Len(t, testWorkbench.Spec.SessionConfig.Pod.Env, 2)
	assert.Equal(t, "CONNECT_ENV", testConnect.Spec.SessionConfig.Pod.Env[0].Name)
	assert.Equal(t, "some-value", testConnect.Spec.SessionConfig.Pod.Env[0].Value)
}

// TestSiteReconciler_EnvVars verifies that the new envVars field, including a
// valueFrom.secretKeyRef entry, propagates from the Site spec to each product CR
// spec for Workbench, Connect, and Package Manager.
func TestSiteReconciler_EnvVars(t *testing.T) {
	siteName := "env-vars"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)

	envVars := func(prefix string) []corev1.EnvVar {
		return []corev1.EnvVar{
			{
				Name:  prefix + "_PLAIN",
				Value: "plain-value",
			},
			{
				Name: prefix + "_FROM_SECRET",
				ValueFrom: &corev1.EnvVarSource{
					SecretKeyRef: &corev1.SecretKeySelector{
						LocalObjectReference: corev1.LocalObjectReference{Name: "my-secret"},
						Key:                  "api-key",
					},
				},
			},
		}
	}

	site.Spec.Workbench.EnvVars = envVars("WB")
	site.Spec.Connect.EnvVars = envVars("CONNECT")
	site.Spec.PackageManager.EnvVars = envVars("PM")

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	assertEnvVars := func(t *testing.T, prefix string, got []corev1.EnvVar) {
		t.Helper()
		assert.Equal(t, envVars(prefix), got)
	}

	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)
	assertEnvVars(t, "WB", testWorkbench.Spec.EnvVars)

	testConnect := getConnect(t, cli, siteNamespace, siteName)
	assertEnvVars(t, "CONNECT", testConnect.Spec.EnvVars)

	testPackageManager := getPackageManager(t, cli, siteNamespace, siteName)
	assertEnvVars(t, "PM", testPackageManager.Spec.EnvVars)
}

func TestSiteLoggingAndDebug(t *testing.T) {
	siteName := "logging-site"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	site.Spec.Debug = true
	site.Spec.LogFormat = product.LogFormatJson

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testConnect := getConnect(t, cli, siteNamespace, siteName)

	assert.True(t, testConnect.Spec.Debug)
	assert.Equal(t, v1beta1.ConnectServiceLogFormatJson, string(testConnect.Spec.Config.Logging.ServiceLogFormat))

	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)

	assert.Equal(t, v1beta1.WorkbenchLogFormatJson, string(testWorkbench.Spec.Config.Logging.All.LogMessageFormat))
}

func TestSiteReplicas(t *testing.T) {
	siteName := "replicas-site"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	site.Spec.Workbench.Replicas = 3
	site.Spec.Connect.Replicas = 2
	site.Spec.Flightdeck.Replicas = 1

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testConnect := getConnect(t, cli, siteNamespace, siteName)
	assert.Equal(t, 2, testConnect.Spec.Replicas)

	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)
	assert.Equal(t, 3, testWorkbench.Spec.Replicas)

	testPackageManager := getPackageManager(t, cli, siteNamespace, siteName)
	assert.Equal(t, 1, testPackageManager.Spec.Replicas)

	testFlightdeck := getFlightdeck(t, cli, siteNamespace, siteName)
	assert.Equal(t, 1, testFlightdeck.Spec.Replicas)
}

func TestSiteVolumeSource(t *testing.T) {
	siteName := "volume-site"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	site.Spec.VolumeSource = v1beta1.VolumeSource{
		Type:    v1beta1.VolumeSourceTypeFsxZfs,
		DnsName: "some-dns.name",
	}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	// test that volumes are created
	testConnect := getConnect(t, cli, siteNamespace, siteName)

	assert.NotNil(t, testConnect.Spec.Volume)
	assert.True(t, testConnect.Spec.Volume.Create)
	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)

	assert.True(t, testWorkbench.Spec.Volume.Create)
	assert.NotNil(t, testWorkbench.Spec.Volume)

	// NFS
	site.Spec.VolumeSource = v1beta1.VolumeSource{
		Type:    v1beta1.VolumeSourceTypeNfs,
		DnsName: "some-nfs.name",
	}
	cli, _, err = runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)
	// test that volumes are created
	testConnect = getConnect(t, cli, siteNamespace, siteName)

	assert.NotNil(t, testConnect.Spec.Volume)
	assert.True(t, testConnect.Spec.Volume.Create)
	testWorkbench = getWorkbench(t, cli, siteNamespace, siteName)

	assert.True(t, testWorkbench.Spec.Volume.Create)
	assert.NotNil(t, testWorkbench.Spec.Volume)
}

func getConnect(t *testing.T, cli client.Client, siteNamespace, siteName string) *v1beta1.Connect {
	connect := &v1beta1.Connect{}
	err := cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, connect, &client.GetOptions{})
	assert.Nil(t, err)

	connect.APIVersion = "core.posit.team/v1beta1"
	connect.Kind = "Connect"
	return connect
}

func getWorkbench(t *testing.T, cli client.Client, siteNamespace, siteName string) *v1beta1.Workbench {
	workbench := &v1beta1.Workbench{}
	err := cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, workbench, &client.GetOptions{})
	assert.Nil(t, err)

	workbench.APIVersion = "core.posit.team/v1beta1"
	workbench.Kind = "Workbench"
	return workbench
}

func getPackageManager(t *testing.T, cli client.Client, siteNamespace, siteName string) *v1beta1.PackageManager {
	pm := &v1beta1.PackageManager{}
	err := cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, pm, &client.GetOptions{})
	assert.Nil(t, err)
	return pm
}

func getFlightdeck(t *testing.T, cli client.Client, siteNamespace, siteName string) *v1beta1.Flightdeck {
	fd := &v1beta1.Flightdeck{}
	err := cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, fd, &client.GetOptions{})
	assert.Nil(t, err)
	return fd
}

func getDeployment(t *testing.T, cli client.Client, siteNamespace, deploymentName string) *appsv1.Deployment {
	dep := &appsv1.Deployment{}
	err := cli.Get(context.TODO(), client.ObjectKey{Name: deploymentName, Namespace: siteNamespace}, dep, &client.GetOptions{})
	assert.Nil(t, err)
	return dep
}

func getMiddleware(t *testing.T, cli client.Client, siteNamespace, siteName string) *v1alpha1.Middleware {
	middleware := &v1alpha1.Middleware{}
	err := cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, middleware, &client.GetOptions{})
	assert.Nil(t, err)

	return middleware
}

func getPodDisruptionBudget(t *testing.T, cli client.Client, namespace, name string) *policyv1.PodDisruptionBudget {
	pdb := &policyv1.PodDisruptionBudget{}
	err := cli.Get(context.TODO(), client.ObjectKey{Name: name, Namespace: namespace}, pdb, &client.GetOptions{})
	assert.Nil(t, err)
	return pdb
}

func TestSiteReconcileWithTolerations(t *testing.T) {
	siteName := "tolerations-site"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	// SessionTolerations apply to workbench session pods
	site.Spec.Workbench.SessionTolerations = []corev1.Toleration{
		{
			Key:      "workbench-session",
			Operator: corev1.TolerationOpExists,
		},
	}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	// Verify session pods receive the SessionTolerations
	workbench := getWorkbench(t, cli, siteNamespace, siteName)
	assert.NotNil(t, workbench.Spec.SessionConfig)
	assert.NotNil(t, workbench.Spec.SessionConfig.Pod)
	assert.Len(t, workbench.Spec.SessionConfig.Pod.Tolerations, 1)
	assert.Equal(t, "workbench-session", workbench.Spec.SessionConfig.Pod.Tolerations[0].Key)
}

func TestSiteReconcileWithSharedDirectory(t *testing.T) {
	siteName := "shared-site"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	site.Spec.SharedDirectory = "my-shared-dir"

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	// the "site" itself is not created by the operator...
	testConnect := getConnect(t, cli, siteNamespace, siteName)

	assert.Equal(t, site.Name, testConnect.Name)
	assert.Len(t, testConnect.Spec.AdditionalVolumes, 1)
	assert.Equal(t, "shared-site-shared", testConnect.Spec.AdditionalVolumes[0].PvcName)
	assert.Equal(t, fmt.Sprintf("/mnt/%s", site.Spec.SharedDirectory), testConnect.Spec.AdditionalVolumes[0].MountPath)

	// test Workbench too
	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)

	assert.Equal(t, site.Name, testWorkbench.Name)
	assert.Len(t, testWorkbench.Spec.AdditionalVolumes, 1)
	assert.Equal(t, "shared-site-shared", testWorkbench.Spec.AdditionalVolumes[0].PvcName)
	assert.Equal(t, fmt.Sprintf("/mnt/%s", site.Spec.SharedDirectory), testWorkbench.Spec.AdditionalVolumes[0].MountPath)

	// test PVC exists
	pvc := &corev1.PersistentVolumeClaim{}
	err = cli.Get(context.TODO(), client.ObjectKey{Name: "shared-site-shared", Namespace: siteNamespace}, pvc, &client.GetOptions{})
	assert.Nil(t, err)

	assert.Equal(t, "shared-site-shared", pvc.Name)
	assert.Equal(t, siteNamespace, pvc.Namespace)
	assert.Equal(t, corev1.PersistentVolumeAccessMode("ReadWriteMany"), pvc.Spec.AccessModes[0])
	assert.Equal(t, resource.MustParse("10Gi"), pvc.Spec.Resources.Requests[corev1.ResourceStorage])
}

func TestSiteReconcileWithConnectAdditionalVolumes(t *testing.T) {
	siteName := "connect-addl-vol-site"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	site.Spec.SharedDirectory = "my-shared-dir"
	site.Spec.Connect.AdditionalVolumes = []product.VolumeSpec{
		{PvcName: "datasets", MountPath: "/mnt/datasets", ReadOnly: true},
	}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testConnect := getConnect(t, cli, siteNamespace, siteName)
	assert.Len(t, testConnect.Spec.AdditionalVolumes, 2)
	assert.Equal(t, "connect-addl-vol-site-shared", testConnect.Spec.AdditionalVolumes[0].PvcName)
	assert.Equal(t, "datasets", testConnect.Spec.AdditionalVolumes[1].PvcName)
	assert.Equal(t, "/mnt/datasets", testConnect.Spec.AdditionalVolumes[1].MountPath)
	assert.True(t, testConnect.Spec.AdditionalVolumes[1].ReadOnly)

	// Workbench does not receive Connect-only volumes
	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)
	assert.Len(t, testWorkbench.Spec.AdditionalVolumes, 1)
}

func TestSiteAuditedJobsConfiguration(t *testing.T) {
	siteName := "audited-jobs-config-site"
	siteNamespace := "posit-team"

	// Helper function to create int pointers
	intPtr := func(i int) *int {
		return &i
	}

	site := defaultSite(siteName)
	site.Spec.Workbench.AuditedJobs = &v1beta1.AuditedJobsConfig{
		Enabled:            intPtr(1),
		StoragePath:        "/mnt/shared-storage/audited-jobs",
		PrivateKeyPath:     "/etc/rstudio/audited-jobs-private-key.pem",
		PublicKeyPaths:     "/etc/rstudio/audited-jobs-public-key.pem",
		LogLimit:           intPtr(5000),
		DeletionExpiry:     intPtr(60),
		VanillaRequired:    intPtr(1),
		DetailsEnvironment: intPtr(1),
		DetailsUserDefined: intPtr(0),
	}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)

	// Verify that the Audited Jobs configuration was applied to the RServer config
	assert.NotNil(t, testWorkbench.Spec.Config.RServer)
	assert.Equal(t, intPtr(1), testWorkbench.Spec.Config.RServer.AuditedJobs)
	assert.Equal(t, "/mnt/shared-storage/audited-jobs", testWorkbench.Spec.Config.RServer.AuditedJobsStoragePath)
	assert.Equal(t, "/etc/rstudio/audited-jobs-private-key.pem", testWorkbench.Spec.Config.RServer.AuditedJobsPrivateKeyPath)
	assert.Equal(t, "/etc/rstudio/audited-jobs-public-key.pem", testWorkbench.Spec.Config.RServer.AuditedJobsPublicKeyPaths)
	assert.Equal(t, intPtr(5000), testWorkbench.Spec.Config.RServer.AuditedJobsLogLimit)
	assert.Equal(t, intPtr(60), testWorkbench.Spec.Config.RServer.AuditedJobsDeletionExpiry)
	assert.Equal(t, intPtr(1), testWorkbench.Spec.Config.RServer.AuditedJobsVanillaRequired)
	assert.Equal(t, intPtr(1), testWorkbench.Spec.Config.RServer.AuditedJobsDetailsEnvironment)
	assert.Equal(t, intPtr(0), testWorkbench.Spec.Config.RServer.AuditedJobsDetailsUserDefined)
}

func TestSiteAuditDatabaseEnabled(t *testing.T) {
	siteName := "audit-database-site"
	siteNamespace := "posit-team"

	site := defaultSite(siteName)
	site.Spec.Workbench.ExperimentalFeatures = &v1beta1.InternalWorkbenchExperimentalFeatures{
		AuditDatabaseEnabled: true,
	}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)

	assert.True(t, testWorkbench.Spec.AuditDatabaseEnabled)
}

func TestSiteAuditDatabaseDisabledByDefault(t *testing.T) {
	siteName := "audit-database-default-site"
	siteNamespace := "posit-team"

	site := defaultSite(siteName)

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)

	assert.False(t, testWorkbench.Spec.AuditDatabaseEnabled)
}

func TestSiteAuditedJobsPartialConfiguration(t *testing.T) {
	siteName := "audited-jobs-partial-site"
	siteNamespace := "posit-team"

	intPtr := func(i int) *int {
		return &i
	}

	site := defaultSite(siteName)
	site.Spec.Workbench.AuditedJobs = &v1beta1.AuditedJobsConfig{
		Enabled:     intPtr(1),
		StoragePath: "/mnt/shared-storage/audited-jobs",
	}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)

	assert.NotNil(t, testWorkbench.Spec.Config.RServer)
	// Set fields should be propagated
	assert.Equal(t, intPtr(1), testWorkbench.Spec.Config.RServer.AuditedJobs)
	assert.Equal(t, "/mnt/shared-storage/audited-jobs", testWorkbench.Spec.Config.RServer.AuditedJobsStoragePath)
	// Unset string fields remain empty string
	assert.Equal(t, "", testWorkbench.Spec.Config.RServer.AuditedJobsPrivateKeyPath)
	assert.Equal(t, "", testWorkbench.Spec.Config.RServer.AuditedJobsPublicKeyPaths)
	// Unset *int fields should be nil
	assert.Nil(t, testWorkbench.Spec.Config.RServer.AuditedJobsLogLimit)
	assert.Nil(t, testWorkbench.Spec.Config.RServer.AuditedJobsDeletionExpiry)
	assert.Nil(t, testWorkbench.Spec.Config.RServer.AuditedJobsVanillaRequired)
	assert.Nil(t, testWorkbench.Spec.Config.RServer.AuditedJobsDetailsEnvironment)
	assert.Nil(t, testWorkbench.Spec.Config.RServer.AuditedJobsDetailsUserDefined)
}

func TestSitePositronVersionAutoDerivesExe(t *testing.T) {
	// When PositronSettings.Version is set and Exe is unset, the controller
	// should auto-derive the exe path and populate the three
	// launcher-positron-init-container-* keys on rserver.conf.
	siteName := "positron-version-derive"
	siteNamespace := "posit-team"

	site := defaultSite(siteName)
	site.Spec.Workbench.PositronSettings.Version = "2026.04.0-269"

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)

	// Exe is auto-derived from the version.
	assert.NotNil(t, testWorkbench.Spec.Config.WorkbenchSessionIniConfig.Positron)
	assert.Equal(t,
		"/usr/lib/rstudio-server/bin/positron-server/2026.04.0-269/bin/positron-server",
		testWorkbench.Spec.Config.WorkbenchSessionIniConfig.Positron.Exe,
	)

	// rserver.conf positron init-container keys are populated.
	assert.NotNil(t, testWorkbench.Spec.Config.RServer)
	if assert.NotNil(t, testWorkbench.Spec.Config.RServer.LauncherPositronInitContainerEnabled) {
		assert.Equal(t, 1, *testWorkbench.Spec.Config.RServer.LauncherPositronInitContainerEnabled)
	}
	if assert.NotNil(t, testWorkbench.Spec.Config.RServer.LauncherPositronInitContainerImageName) {
		assert.Equal(t, "posit/workbench-positron-init", *testWorkbench.Spec.Config.RServer.LauncherPositronInitContainerImageName)
	}
	if assert.NotNil(t, testWorkbench.Spec.Config.RServer.LauncherPositronInitContainerImageTag) {
		assert.Equal(t, "2026.04.0-269", *testWorkbench.Spec.Config.RServer.LauncherPositronInitContainerImageTag)
	}
}

func TestSitePositronVersionUserExeOverrideWins(t *testing.T) {
	// When PositronSettings.Version AND PositronSettings.Exe are both set,
	// the user-supplied Exe must win — derivePositronExe should not clobber
	// it. The three rserver.conf keys are still populated based on Version.
	siteName := "positron-version-override"
	siteNamespace := "posit-team"

	site := defaultSite(siteName)
	site.Spec.Workbench.PositronSettings.Version = "2026.04.0-269"
	site.Spec.Workbench.PositronSettings.Exe = "/opt/custom/positron-server"

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)

	assert.NotNil(t, testWorkbench.Spec.Config.WorkbenchSessionIniConfig.Positron)
	assert.Equal(t,
		"/opt/custom/positron-server",
		testWorkbench.Spec.Config.WorkbenchSessionIniConfig.Positron.Exe,
	)

	// Init-container keys still populated based on Version.
	assert.NotNil(t, testWorkbench.Spec.Config.RServer)
	if assert.NotNil(t, testWorkbench.Spec.Config.RServer.LauncherPositronInitContainerEnabled) {
		assert.Equal(t, 1, *testWorkbench.Spec.Config.RServer.LauncherPositronInitContainerEnabled)
	}
	if assert.NotNil(t, testWorkbench.Spec.Config.RServer.LauncherPositronInitContainerImageName) {
		assert.Equal(t, "posit/workbench-positron-init", *testWorkbench.Spec.Config.RServer.LauncherPositronInitContainerImageName)
	}
	if assert.NotNil(t, testWorkbench.Spec.Config.RServer.LauncherPositronInitContainerImageTag) {
		assert.Equal(t, "2026.04.0-269", *testWorkbench.Spec.Config.RServer.LauncherPositronInitContainerImageTag)
	}
}

func TestSitePositronVersionUnsetLeavesExeEmpty(t *testing.T) {
	// When PositronSettings.Version is unset and Exe is unset, Exe stays
	// empty and the three positron init-container pointer fields are nil
	// so omitempty drops them from rserver.conf entirely. Workbench's
	// strict program-options parser rejects unknown keys, so we must not
	// emit them when no Positron Pro version is pinned.
	siteName := "positron-version-unset"
	siteNamespace := "posit-team"

	site := defaultSite(siteName)
	// PositronSettings left untouched — Version="" and Exe="".

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)

	assert.NotNil(t, testWorkbench.Spec.Config.WorkbenchSessionIniConfig.Positron)
	assert.Equal(t, "", testWorkbench.Spec.Config.WorkbenchSessionIniConfig.Positron.Exe)

	assert.NotNil(t, testWorkbench.Spec.Config.RServer)
	assert.Nil(t, testWorkbench.Spec.Config.RServer.LauncherPositronInitContainerEnabled)
	assert.Nil(t, testWorkbench.Spec.Config.RServer.LauncherPositronInitContainerImageName)
	assert.Nil(t, testWorkbench.Spec.Config.RServer.LauncherPositronInitContainerImageTag)
}

func TestSiteJupyterConfiguration(t *testing.T) {
	siteName := "jupyter-config-site"
	siteNamespace := "posit-team"

	site := defaultSite(siteName)
	site.Spec.Workbench.JupyterConfig = &v1beta1.WorkbenchJupyterConfig{
		NotebooksEnabled:             0,
		LabsEnabled:                  1,
		JupyterExe:                   "/opt/jupyter/bin/jupyter",
		LabVersion:                   "4.0.0",
		NotebookVersion:              "7.0.0",
		SessionCullMinutes:           60,
		SessionShutdownMinutes:       15,
		DefaultSessionCluster:        "custom-cluster",
		DefaultSessionContainerImage: "custom/jupyter:latest",
	}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)

	// Verify that the Jupyter configuration was applied
	assert.NotNil(t, testWorkbench.Spec.Config.WorkbenchIniConfig.Jupyter)
	assert.Equal(t, 0, testWorkbench.Spec.Config.WorkbenchIniConfig.Jupyter.NotebooksEnabled)
	assert.Equal(t, 1, testWorkbench.Spec.Config.WorkbenchIniConfig.Jupyter.LabsEnabled)
	assert.Equal(t, "/opt/jupyter/bin/jupyter", testWorkbench.Spec.Config.WorkbenchIniConfig.Jupyter.JupyterExe)
	assert.Equal(t, "4.0.0", testWorkbench.Spec.Config.WorkbenchIniConfig.Jupyter.LabVersion)
	assert.Equal(t, "7.0.0", testWorkbench.Spec.Config.WorkbenchIniConfig.Jupyter.NotebookVersion)
	assert.Equal(t, 60, testWorkbench.Spec.Config.WorkbenchIniConfig.Jupyter.SessionCullMinutes)
	assert.Equal(t, 15, testWorkbench.Spec.Config.WorkbenchIniConfig.Jupyter.SessionShutdownMinutes)
	assert.Equal(t, "custom-cluster", testWorkbench.Spec.Config.WorkbenchIniConfig.Jupyter.DefaultSessionCluster)
	assert.Equal(t, "custom/jupyter:latest", testWorkbench.Spec.Config.WorkbenchIniConfig.Jupyter.DefaultSessionContainerImage)
}

func TestSiteConnectDatabaseSchemas(t *testing.T) {
	siteName := "connect-schemas-site"
	siteNamespace := "posit-team"

	// Test with custom schemas
	site := defaultSite(siteName)
	// Initialize Connect and DatabaseSettings
	site.Spec.Connect = v1beta1.InternalConnectSpec{
		DatabaseSettings: &v1beta1.DatabaseSettings{
			Schema:                "custom_connect_schema",
			InstrumentationSchema: "custom_metrics_schema",
		},
	}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testConnect := getConnect(t, cli, siteNamespace, siteName)

	// Verify that the custom schema values were passed to the Connect controller
	assert.Equal(t, "custom_connect_schema", testConnect.Spec.DatabaseConfig.Schema)
	assert.Equal(t, "custom_metrics_schema", testConnect.Spec.DatabaseConfig.InstrumentationSchema)

	// Test with empty string schemas
	siteNameEmpty := "connect-empty-schemas-site"
	siteEmpty := defaultSite(siteNameEmpty)
	// Explicitly set empty schemas to ensure they are passed as empty
	siteEmpty.Spec.Connect = v1beta1.InternalConnectSpec{
		DatabaseSettings: &v1beta1.DatabaseSettings{
			Schema:                "",
			InstrumentationSchema: "",
		},
	}

	cliEmpty, _, err := runFakeSiteReconciler(t, siteNamespace, siteNameEmpty, siteEmpty)
	assert.Nil(t, err)

	testConnectEmpty := getConnect(t, cliEmpty, siteNamespace, siteNameEmpty)

	// Verify that empty schema values are correctly passed through
	// (The Connect controller will apply the default values of "connect" and "instrumentation" later)
	assert.Empty(t, testConnectEmpty.Spec.DatabaseConfig.Schema)
	assert.Empty(t, testConnectEmpty.Spec.DatabaseConfig.InstrumentationSchema)

	// Test with completely omitted schema fields (default behavior)
	siteNameOmitted := "connect-omitted-schemas-site"
	siteOmitted := defaultSite(siteNameOmitted)
	// Initialize Connect without DatabaseSettings to simulate omitted fields
	siteOmitted.Spec.Connect = v1beta1.InternalConnectSpec{}

	cliOmitted, _, err := runFakeSiteReconciler(t, siteNamespace, siteNameOmitted, siteOmitted)
	assert.Nil(t, err)

	testConnectOmitted := getConnect(t, cliOmitted, siteNamespace, siteNameOmitted)

	// When schema fields are omitted in the Site CR, empty strings are passed to the Connect CR
	// The Connect controller will then apply its defaults ("connect" and "instrumentation")
	assert.Empty(t, testConnectOmitted.Spec.DatabaseConfig.Schema)
	assert.Empty(t, testConnectOmitted.Spec.DatabaseConfig.InstrumentationSchema)
}

func TestSiteReconcileWithSmtp(t *testing.T) {
	siteName := "smtp-site"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	site.Spec.Connect.ExperimentalFeatures = &v1beta1.InternalConnectExperimentalFeatures{
		MailSender: "my-email@address.com",
	}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testConnect := getConnect(t, cli, siteNamespace, siteName)
	assert.Equal(t, site.Spec.Connect.ExperimentalFeatures.MailSender, testConnect.Spec.Config.Server.SenderEmail)
	assert.Equal(t, "SMTP", testConnect.Spec.Config.Server.EmailProvider)
}

func TestSiteReconcileWithSA(t *testing.T) {
	r := require.New(t)
	localTestEnv := localtest.LocalTestEnv{}
	cli, cliScheme, log, err := localTestEnv.Start(loadSchemes)

	r.NoError(err)

	t.Cleanup(func() {
		r.NoError(localTestEnv.Stop())
	})

	site := defaultSite("test-site")
	site.Spec.Workbench.ExperimentalFeatures = &v1beta1.InternalWorkbenchExperimentalFeatures{
		SessionServiceAccountName: "test-sa",
	}
	site.Spec.Workbench.NodeSelector = map[string]string{"team": "posit"}

	rec := SiteReconciler{
		Client: cli,
		Scheme: cliScheme,
		Log:    log,
	}

	req := ctrl.Request{
		NamespacedName: types.NamespacedName{
			Namespace: "posit-team",
			Name:      "test-sa",
		},
	}
	res, err := rec.reconcileResources(context.TODO(), req, site)
	if err != nil {
		t.Logf("Result: %v", res)
	}
	r.NoError(err)

	// turn on privileged
	site.Spec.Workbench.ExperimentalFeatures.PrivilegedSessions = true
	res, err = rec.reconcileResources(context.TODO(), req, site)
	if err != nil {
		t.Logf("Result: %v", res)
	}
	r.NoError(err)

	// check that workbench looks how we expect
	tmpWorkbench := &v1beta1.Workbench{}
	err = cli.Get(context.TODO(), req.NamespacedName, tmpWorkbench, &client.GetOptions{})
	r.NoError(err)
	r.NotNil(tmpWorkbench)
	r.True(*tmpWorkbench.Spec.SessionConfig.Pod.ContainerSecurityContext.Privileged)
	r.Equal(tmpWorkbench.Spec.SessionConfig.Pod.NodeSelector["team"], "posit")

	// turn off service-account
	site.Spec.Workbench.ExperimentalFeatures.SessionServiceAccountName = ""
	res, err = rec.reconcileResources(context.TODO(), req, site)
	if err != nil {
		t.Logf("Result: %v", res)
	}
	r.NoError(err)
}

func TestSiteReconcileWithExperimental(t *testing.T) {
	localTestEnv := localtest.LocalTestEnv{}
	cli, cliScheme, log, err := localTestEnv.Start(loadSchemes)
	t.Cleanup(func() {
		assert.NoError(t, localTestEnv.Stop())
	})

	assert.Nil(t, err)

	site := defaultSite("experimental-site")
	site.Spec.Workbench.ExperimentalFeatures = &v1beta1.InternalWorkbenchExperimentalFeatures{
		SessionSaveActionDefault: v1beta1.SessionSaveActionYes,
	}

	rec := SiteReconciler{
		Client: cli,
		Scheme: cliScheme,
		Log:    log,
	}

	req := ctrl.Request{
		NamespacedName: types.NamespacedName{
			Namespace: "posit-team",
			Name:      "test-sa",
		},
	}
	_, err = rec.reconcileResources(context.TODO(), req, site)
	assert.Nil(t, err)

	// check that workbench looks how we expect
	tmpWorkbench := &v1beta1.Workbench{}
	err = cli.Get(context.TODO(), req.NamespacedName, tmpWorkbench, &client.GetOptions{})
	assert.Nil(t, err)
	assert.NotNil(t, tmpWorkbench)
	assert.NotNil(t, tmpWorkbench.Spec.Config.RSession)
	assert.Equal(t, v1beta1.SessionSaveActionYes, string(tmpWorkbench.Spec.Config.RSession.SessionSaveActionDefault))

	site.Spec.Workbench.ExperimentalFeatures.SessionSaveActionDefault = ""
	site.Spec.Workbench.ExperimentalFeatures.VsCodePath = "/some/path"

	_, err = rec.reconcileResources(context.TODO(), req, site)
	assert.Nil(t, err)

	// check that things look right
	err = cli.Get(context.TODO(), req.NamespacedName, tmpWorkbench, &client.GetOptions{})
	assert.Nil(t, err)
	assert.NotNil(t, tmpWorkbench)
	assert.NotNil(t, tmpWorkbench.Spec.Config.VsCode)
	assert.Equal(t, "/some/path", tmpWorkbench.Spec.Config.WorkbenchIniConfig.VsCode.Exe)

	site.Spec.Workbench.ExperimentalFeatures.VsCodePath = ""
	site.Spec.Workbench.ExperimentalFeatures.DatabricksForceEnabled = true

	_, err = rec.reconcileResources(context.TODO(), req, site)
	assert.Nil(t, err)

	// check that things look right
	err = cli.Get(context.TODO(), req.NamespacedName, tmpWorkbench, &client.GetOptions{})
	assert.Nil(t, err)
	assert.NotNil(t, tmpWorkbench)
	assert.NotNil(t, tmpWorkbench.Spec.Config.RServer)
	assert.Equal(t, 1, tmpWorkbench.Spec.Config.RServer.DatabricksEnabled)
}

func TestSiteKeycloak(t *testing.T) {
	siteName := "keycloak"
	siteNamespace := "posit-team"

	err := product.GlobalTestSecretProvider.SetSecret("main-database-url", "postgres://my-url:5432/my-db")
	assert.Nil(t, err)
	siteKey := client.ObjectKey{Name: siteName, Namespace: siteNamespace}
	site := defaultSite("keycloak")
	site.Spec.Keycloak = v1beta1.InternalKeycloakSpec{
		Enabled:         true,
		Image:           "",
		ImagePullPolicy: "",
		NodeSelector:    nil,
	}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	// the "site" itself is not created by the operator...
	testConnect := &v1beta1.Connect{}
	err = cli.Get(context.TODO(), siteKey, testConnect, &client.GetOptions{})
	assert.Nil(t, err)

	assert.Equal(t, site.Name, testConnect.Name)
	assert.Equal(t, site.Namespace, testConnect.Namespace)

	testKeycloakList := &v2alpha1.KeycloakList{}
	err = cli.List(context.TODO(), testKeycloakList, &client.ListOptions{})
	assert.Nil(t, err)
	assert.Len(t, testKeycloakList.Items, 1)
	fmt.Printf("Keycloak List: %+v\n", testKeycloakList)

	// should be able to find a keycloak
	testKeycloak := &v2alpha1.Keycloak{}
	keycloakName := fmt.Sprintf("%s-keycloak", site.Name)
	keycloakKey := client.ObjectKey{Name: keycloakName, Namespace: siteNamespace}
	err = cli.Get(context.TODO(), keycloakKey, testKeycloak, &client.GetOptions{})
	assert.Nil(t, err)

	// name should have a "-keycloak" suffix to ensure operator adds that distinction
	assert.Equal(t, keycloakName, testKeycloak.Name)
	assert.Equal(t, site.Namespace, testKeycloak.Namespace)

	testPostgres := &v1beta1.PostgresDatabase{}
	err = cli.Get(context.TODO(), keycloakKey, testPostgres, &client.GetOptions{})

	assert.Nil(t, err)
	assert.Equal(t, keycloakName, testPostgres.Name)
	assert.Equal(t, site.Namespace, testPostgres.Namespace)

	testTraefik := &v1alpha1.Middleware{}
	middlewareName := fmt.Sprintf("%s-keycloak-forward", site.Name)
	middlewareKey := client.ObjectKey{Name: middlewareName, Namespace: siteNamespace}
	err = cli.Get(context.TODO(), middlewareKey, testTraefik, &client.GetOptions{})

	assert.Nil(t, err)
	assert.Equal(t, middlewareName, testTraefik.Name)
	assert.Equal(t, site.Namespace, testTraefik.Namespace)
}

func TestSiteKeycloakCustomImage(t *testing.T) {
	siteName := "keycloak-custom-image"
	siteNamespace := "posit-team"
	customImage := "quay.io/my-company/my-keycloak:latest"

	err := product.GlobalTestSecretProvider.SetSecret("main-database-url", "postgres://my-url:5432/my-db")
	assert.Nil(t, err)

	site := defaultSite(siteName)
	site.Spec.Keycloak = v1beta1.InternalKeycloakSpec{
		Enabled:         true,
		Image:           customImage,
		ImagePullPolicy: "",
		NodeSelector:    nil,
	}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	// Verify that the Keycloak CR was created with the custom image
	testKeycloak := &v2alpha1.Keycloak{}
	keycloakName := fmt.Sprintf("%s-keycloak", site.Name)
	keycloakKey := client.ObjectKey{Name: keycloakName, Namespace: siteNamespace}
	err = cli.Get(context.TODO(), keycloakKey, testKeycloak, &client.GetOptions{})
	assert.Nil(t, err)

	// Verify the custom image is set in the Keycloak spec
	assert.Equal(t, customImage, testKeycloak.Spec.Image, "Custom Keycloak image should be set in the Keycloak CR")
	assert.Equal(t, keycloakName, testKeycloak.Name)
	assert.Equal(t, site.Namespace, testKeycloak.Namespace)
}

func TestSiteKeycloakWithoutCustomImage(t *testing.T) {
	siteName := "keycloak-no-custom-image"
	siteNamespace := "posit-team"

	err := product.GlobalTestSecretProvider.SetSecret("main-database-url", "postgres://my-url:5432/my-db")
	assert.Nil(t, err)

	site := defaultSite(siteName)
	site.Spec.Keycloak = v1beta1.InternalKeycloakSpec{
		Enabled:         true,
		Image:           "", // No custom image specified
		ImagePullPolicy: "",
		NodeSelector:    nil,
	}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	// Verify that the Keycloak CR was created without a custom image
	testKeycloak := &v2alpha1.Keycloak{}
	keycloakName := fmt.Sprintf("%s-keycloak", site.Name)
	keycloakKey := client.ObjectKey{Name: keycloakName, Namespace: siteNamespace}
	err = cli.Get(context.TODO(), keycloakKey, testKeycloak, &client.GetOptions{})
	assert.Nil(t, err)

	// Verify the image field is empty when no custom image is specified
	assert.Empty(t, testKeycloak.Spec.Image, "Keycloak image should be empty when no custom image is specified")
	assert.Equal(t, keycloakName, testKeycloak.Name)
	assert.Equal(t, site.Namespace, testKeycloak.Namespace)
}

func TestSiteWorkbenchLoadBalancing(t *testing.T) {
	sharedPVName := func(siteName string) string { return siteName + "-workbench-shared-storage" }
	hasPV := func(t *testing.T, cli client.Client, name string) bool {
		t.Helper()
		err := cli.Get(context.TODO(), client.ObjectKey{Name: name}, &corev1.PersistentVolume{})
		if err == nil {
			return true
		}
		require.True(t, apierrors.IsNotFound(err), "unexpected error: %v", err)
		return false
	}
	volumeSources := map[string]v1beta1.VolumeSource{
		"fsx": {Type: v1beta1.VolumeSourceTypeFsxZfs, DnsName: "some-dns.name"},
		"nfs": {Type: v1beta1.VolumeSourceTypeNfs, DnsName: "some-nfs.name"},
	}

	for name, vs := range volumeSources {
		t.Run(name+"_default_enabled", func(t *testing.T) {
			siteName := "lb-default-" + name
			site := defaultSite(siteName)
			site.Spec.VolumeSource = vs

			cli, _, err := runFakeSiteReconciler(t, "posit-team", siteName, site)
			require.NoError(t, err)

			rserver := getWorkbench(t, cli, "posit-team", siteName).Spec.Config.RServer
			require.NotNil(t, rserver)
			assert.Equal(t, 1, rserver.LoadBalancingEnabled)
			assert.Equal(t, "/mnt/shared-storage", rserver.ServerSharedStoragePath)
			assert.True(t, hasPV(t, cli, sharedPVName(siteName)))
			_, found := getWorkbench(t, cli, "posit-team", siteName).CreateVolumeFactory(&v1beta1.WorkbenchConfig{}).Vols["server-shared-storage-volume"]
			assert.True(t, found)
		})

		t.Run(name+"_disabled", func(t *testing.T) {
			siteName := "lb-disabled-" + name
			site := defaultSite(siteName)
			site.Spec.VolumeSource = vs
			site.Spec.Workbench.LoadBalancingEnabled = ptr.To(false)

			cli, _, err := runFakeSiteReconciler(t, "posit-team", siteName, site)
			require.NoError(t, err)

			rserver := getWorkbench(t, cli, "posit-team", siteName).Spec.Config.RServer
			require.NotNil(t, rserver)
			assert.Equal(t, 0, rserver.LoadBalancingEnabled)
			assert.Empty(t, rserver.ServerSharedStoragePath)
			assert.False(t, hasPV(t, cli, sharedPVName(siteName)))
			_, found := getWorkbench(t, cli, "posit-team", siteName).CreateVolumeFactory(&v1beta1.WorkbenchConfig{}).Vols["server-shared-storage-volume"]
			assert.False(t, found)
			// other workbench volumes are still provisioned
			assert.True(t, hasPV(t, cli, siteName+"-workbench"))
		})
	}
}

func TestSiteWorkbenchLoadBalancingOffDropsSharedStorageReferences(t *testing.T) {
	siteName := "lb-off-refs"
	site := defaultSite(siteName)
	site.Spec.Workbench.LoadBalancingEnabled = ptr.To(false)
	site.Spec.Workbench.AuditedJobs = &v1beta1.AuditedJobsConfig{
		Enabled:     ptr.To(1),
		StoragePath: "/mnt/shared-storage/audited-jobs",
	}

	cli, _, err := runFakeSiteReconciler(t, "posit-team", siteName, site)
	require.NoError(t, err)

	wb := getWorkbench(t, cli, "posit-team", siteName)
	assert.Empty(t, wb.Spec.Config.RServer.AuditedJobsStoragePath)
	assert.Equal(t, ptr.To(1), wb.Spec.Config.RServer.AuditedJobs)

	for _, vf := range []*product.VolumeFactory{wb.CreateVolumeFactory(&wb.Spec.Config), wb.CreateSessionVolumeFactory(&wb.Spec.Config)} {
		_, found := vf.Vols["server-shared-storage-volume"]
		assert.False(t, found)
	}

	// a path outside the shared-storage mount is kept
	site.Spec.Workbench.AuditedJobs.StoragePath = "/var/lib/audit"
	cli, _, err = runFakeSiteReconciler(t, "posit-team", siteName, site)
	require.NoError(t, err)
	assert.Equal(t, "/var/lib/audit", getWorkbench(t, cli, "posit-team", siteName).Spec.Config.RServer.AuditedJobsStoragePath)
}

func TestSiteWorkbenchLoadBalancingOffAuditStorage(t *testing.T) {
	const auditPath = "/mnt/shared-storage/audited-jobs"
	vol := func(mountPath string, readOnly bool) product.VolumeSpec {
		return product.VolumeSpec{PvcName: "audit" + strings.ReplaceAll(mountPath, "/", "-"), MountPath: mountPath, ReadOnly: readOnly}
	}
	tests := []struct {
		name        string
		lb          bool
		disabled    bool
		storagePath string
		volumes     []product.VolumeSpec
		sharedDir   string
		wantPath    string
		wantWarning bool
	}{
		{name: "lb-on", lb: true, storagePath: auditPath, wantPath: auditPath},
		{name: "uncovered", storagePath: auditPath, wantWarning: true},
		{name: "audited-jobs-off", disabled: true, storagePath: auditPath},
		{name: "covered", storagePath: auditPath, volumes: []product.VolumeSpec{vol(auditPath, false)}, wantPath: auditPath},
		{name: "covered-by-parent", storagePath: auditPath, volumes: []product.VolumeSpec{vol("/mnt//shared-storage/", false)}, wantPath: auditPath},
		{name: "covered-by-shared-directory", storagePath: auditPath, sharedDir: "shared-storage", wantPath: auditPath},
		{name: "read-only", storagePath: auditPath, volumes: []product.VolumeSpec{vol(auditPath, true)}, wantWarning: true},
		{name: "read-only-nested", storagePath: auditPath, volumes: []product.VolumeSpec{vol("/mnt/shared-storage", false), vol(auditPath, true)}, wantWarning: true},
		{name: "sibling-volume", storagePath: auditPath, volumes: []product.VolumeSpec{vol(auditPath+"-old", false)}, wantWarning: true},
		{name: "repeated-separator", storagePath: "/mnt//shared-storage/audited-jobs", wantWarning: true},
		{name: "dot-component", storagePath: "/mnt/./shared-storage/audited-jobs", wantWarning: true},
		{name: "sibling-path", storagePath: "/mnt/shared-storage-backup/audit", wantPath: "/mnt/shared-storage-backup/audit"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			site := defaultSite("audit-" + tt.name)
			site.Spec.SharedDirectory = tt.sharedDir
			site.Spec.Workbench.LoadBalancingEnabled = ptr.To(tt.lb)
			site.Spec.Workbench.AdditionalVolumes = tt.volumes
			enabled := 1
			if tt.disabled {
				enabled = 0
			}
			site.Spec.Workbench.AuditedJobs = &v1beta1.AuditedJobsConfig{Enabled: ptr.To(enabled), StoragePath: tt.storagePath}

			cli, _, err := runFakeSiteReconciler(t, "posit-team", site.Name, site)
			require.NoError(t, err)

			assert.Equal(t, tt.wantPath, getWorkbench(t, cli, "posit-team", site.Name).Spec.Config.RServer.AuditedJobsStoragePath)
			cond := meta.FindStatusCondition(site.Status.Conditions, status.TypeAuditStorageNotPersistent)
			if !tt.wantWarning {
				assert.Nil(t, cond)
				return
			}
			require.NotNil(t, cond)
			assert.Equal(t, metav1.ConditionTrue, cond.Status)

			// the warning goes away once a writable volume covers the path
			site.Spec.Workbench.AdditionalVolumes = []product.VolumeSpec{vol(auditPath, false)}
			_, _, err = runFakeSiteReconciler(t, "posit-team", site.Name, site)
			require.NoError(t, err)
			assert.Nil(t, meta.FindStatusCondition(site.Status.Conditions, status.TypeAuditStorageNotPersistent))
		})
	}
}

// TestSiteCRD_LoadBalancingReplicas checks the CEL rule against a real API server.
func TestSiteCRD_LoadBalancingReplicas(t *testing.T) {
	localTestEnv := localtest.LocalTestEnv{}
	cli, _, _, err := localTestEnv.Start(loadSchemes)
	t.Cleanup(func() { require.NoError(t, localTestEnv.Stop()) })
	require.NoError(t, err)

	tests := []struct {
		name     string
		lb       *bool
		replicas int // 0 is omitted
		wantErr  bool
	}{
		{"off-two", ptr.To(false), 2, true},
		{"off-one", ptr.To(false), 1, false},
		{"off-omitted", ptr.To(false), 0, false},
		{"on-two", ptr.To(true), 2, false},
		{"default-two", nil, 2, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			site := defaultSite("lb-replicas-" + tt.name)
			site.UID = ""
			site.Spec.Workbench.LoadBalancingEnabled = tt.lb
			site.Spec.Workbench.Replicas = tt.replicas
			err := cli.Create(context.TODO(), site)
			if tt.wantErr {
				require.ErrorContains(t, err, "replicas must be 1 or unset when loadBalancingEnabled is false")
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestSiteWorkbenchAdminGroupsDefault(t *testing.T) {
	siteName := "admin-groups-default"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)

	// Verify that the default admin group is used when AdminGroups is not specified
	assert.Equal(t, "workbench-admin", testWorkbench.Spec.Config.RServer.AdminGroup)
}

func TestSiteWorkbenchAdminGroupsSingle(t *testing.T) {
	siteName := "admin-groups-single"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	site.Spec.Workbench.AdminGroups = []string{"super-admins"}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)

	// Verify that the single admin group is set correctly
	assert.Equal(t, "super-admins", testWorkbench.Spec.Config.RServer.AdminGroup)
}

func TestSiteWorkbenchAdminGroupsMultiple(t *testing.T) {
	siteName := "admin-groups-multiple"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	site.Spec.Workbench.AdminGroups = []string{"workbench-admin", "super-admins", "it-team"}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)

	// Verify that multiple admin groups are joined with commas
	assert.Equal(t, "workbench-admin,super-admins,it-team", testWorkbench.Spec.Config.RServer.AdminGroup)
}

func TestSiteWorkbenchAdminSuperuserGroupsDefault(t *testing.T) {
	siteName := "admin-superuser-groups-default"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)

	// Verify that when AdminSuperuserGroups is not specified, it defaults to empty
	assert.Equal(t, "", testWorkbench.Spec.Config.RServer.AdminSuperuserGroup)
}

func TestSiteWorkbenchAdminSuperuserGroupsSingle(t *testing.T) {
	siteName := "admin-superuser-groups-single"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	site.Spec.Workbench.AdminSuperuserGroups = []string{"super-admins"}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)

	// Verify that the single admin superuser group is set correctly
	assert.Equal(t, "super-admins", testWorkbench.Spec.Config.RServer.AdminSuperuserGroup)
}

func TestSiteWorkbenchAdminSuperuserGroupsMultiple(t *testing.T) {
	siteName := "admin-superuser-groups-multiple"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	site.Spec.Workbench.AdminSuperuserGroups = []string{"super-admins", "root-admins"}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)

	// Verify that multiple admin superuser groups are joined with commas
	assert.Equal(t, "super-admins,root-admins", testWorkbench.Spec.Config.RServer.AdminSuperuserGroup)
}

func TestSiteReconciler_ConnectSessionImagePullPolicy(t *testing.T) {
	siteName := "connect-session-image-pull-policy"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	site.Spec.Connect.ExperimentalFeatures = &v1beta1.InternalConnectExperimentalFeatures{
		SessionImagePullPolicy: corev1.PullAlways,
	}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testConnect := getConnect(t, cli, siteNamespace, siteName)
	assert.Equal(t, corev1.PullAlways, testConnect.Spec.SessionConfig.Pod.ImagePullPolicy)
}

func TestSiteReconciler_ConnectSessionImagePullPolicyIfNotPresent(t *testing.T) {
	siteName := "connect-session-image-pull-policy-ifnotpresent"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	site.Spec.Connect.ExperimentalFeatures = &v1beta1.InternalConnectExperimentalFeatures{
		SessionImagePullPolicy: corev1.PullIfNotPresent,
	}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testConnect := getConnect(t, cli, siteNamespace, siteName)
	assert.Equal(t, corev1.PullIfNotPresent, testConnect.Spec.SessionConfig.Pod.ImagePullPolicy)
}

func TestSiteReconciler_ConnectSessionImagePullPolicyNever(t *testing.T) {
	siteName := "connect-session-image-pull-policy-never"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	site.Spec.Connect.ExperimentalFeatures = &v1beta1.InternalConnectExperimentalFeatures{
		SessionImagePullPolicy: corev1.PullNever,
	}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testConnect := getConnect(t, cli, siteNamespace, siteName)
	assert.Equal(t, corev1.PullNever, testConnect.Spec.SessionConfig.Pod.ImagePullPolicy)
}

func TestSiteReconciler_WorkbenchSessionImagePullPolicy(t *testing.T) {
	siteName := "workbench-session-image-pull-policy"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	site.Spec.Workbench.ExperimentalFeatures = &v1beta1.InternalWorkbenchExperimentalFeatures{
		SessionImagePullPolicy: corev1.PullAlways,
	}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)
	assert.Equal(t, corev1.PullAlways, testWorkbench.Spec.SessionConfig.Pod.ImagePullPolicy)
}

func TestSiteReconciler_WorkbenchSessionImagePullPolicyIfNotPresent(t *testing.T) {
	siteName := "workbench-session-image-pull-policy-ifnotpresent"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	site.Spec.Workbench.ExperimentalFeatures = &v1beta1.InternalWorkbenchExperimentalFeatures{
		SessionImagePullPolicy: corev1.PullIfNotPresent,
	}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)
	assert.Equal(t, corev1.PullIfNotPresent, testWorkbench.Spec.SessionConfig.Pod.ImagePullPolicy)
}

func TestSiteReconciler_WorkbenchSessionImagePullPolicyNever(t *testing.T) {
	siteName := "workbench-session-image-pull-policy-never"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	site.Spec.Workbench.ExperimentalFeatures = &v1beta1.InternalWorkbenchExperimentalFeatures{
		SessionImagePullPolicy: corev1.PullNever,
	}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)
	assert.Equal(t, corev1.PullNever, testWorkbench.Spec.SessionConfig.Pod.ImagePullPolicy)
}

func TestSiteReconciler_RegisterOnFirstLoginPropagation(t *testing.T) {
	siteName := "register-on-first-login"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	site.Spec.Connect.RegisterOnFirstLogin = ptr.To(true)

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testConnect := getConnect(t, cli, siteNamespace, siteName)
	require.NotNil(t, testConnect.Spec.RegisterOnFirstLogin)
	assert.True(t, *testConnect.Spec.RegisterOnFirstLogin)
}

func TestSiteReconciler_RegisterOnFirstLoginDefaultNil(t *testing.T) {
	siteName := "register-on-first-login-default"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testConnect := getConnect(t, cli, siteNamespace, siteName)
	assert.Nil(t, testConnect.Spec.RegisterOnFirstLogin)
}

func TestSiteReconciler_ConnectCommandArgsPropagation(t *testing.T) {
	siteName := "connect-command-args"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	site.Spec.Connect.Command = []string{"/usr/local/bin/startup.sh"}
	site.Spec.Connect.Args = []string{"--foo"}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testConnect := getConnect(t, cli, siteNamespace, siteName)
	assert.Equal(t, []string{"/usr/local/bin/startup.sh"}, testConnect.Spec.Command)
	assert.Equal(t, []string{"--foo"}, testConnect.Spec.Args)
}

func TestSiteReconciler_ConnectCommandArgsDefaultNil(t *testing.T) {
	siteName := "connect-command-args-default"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testConnect := getConnect(t, cli, siteNamespace, siteName)
	assert.Nil(t, testConnect.Spec.Command)
	assert.Nil(t, testConnect.Spec.Args)
}

func TestSiteReconciler_PackageManagerCommandArgsPropagation(t *testing.T) {
	siteName := "packagemanager-command-args"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	site.Spec.PackageManager.Command = []string{"/usr/local/bin/startup.sh"}
	site.Spec.PackageManager.Args = []string{"--foo"}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testPackageManager := getPackageManager(t, cli, siteNamespace, siteName)
	assert.Equal(t, []string{"/usr/local/bin/startup.sh"}, testPackageManager.Spec.Command)
	assert.Equal(t, []string{"--foo"}, testPackageManager.Spec.Args)
}

func TestSiteReconciler_PackageManagerCommandArgsDefaultNil(t *testing.T) {
	siteName := "packagemanager-command-args-default"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	testPackageManager := getPackageManager(t, cli, siteNamespace, siteName)
	assert.Nil(t, testPackageManager.Spec.Command)
	assert.Nil(t, testPackageManager.Spec.Args)
}

func TestSiteReconciler_BaseDomainNotSet(t *testing.T) {
	siteName := "base-domain-not-set"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	site.Spec.Domain = "example.com"
	site.Spec.Connect.DomainPrefix = "connect"
	site.Spec.Workbench.DomainPrefix = "workbench"
	site.Spec.PackageManager.DomainPrefix = "packagemanager"

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	// Verify default behavior is preserved when BaseDomain is not set
	testConnect := getConnect(t, cli, siteNamespace, siteName)
	assert.Equal(t, "connect.example.com", testConnect.Spec.Url)

	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)
	assert.Equal(t, "workbench.example.com", testWorkbench.Spec.Url)
	// Verify DefaultRSConnectServer uses site domain when BaseDomain not set
	assert.Equal(t, "https://connect.example.com", testWorkbench.Spec.Config.RSession.DefaultRSConnectServer)

	testPackageManager := getPackageManager(t, cli, siteNamespace, siteName)
	assert.Equal(t, "packagemanager.example.com", testPackageManager.Spec.Url)
}

func TestSiteReconciler_BaseDomainConnectOnly(t *testing.T) {
	siteName := "base-domain-connect-only"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	site.Spec.Domain = "example.com"
	site.Spec.Connect.DomainPrefix = "connect"
	site.Spec.Connect.BaseDomain = "connect-custom.com"
	site.Spec.Workbench.DomainPrefix = "workbench"
	site.Spec.PackageManager.DomainPrefix = "packagemanager"

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	// Verify Connect uses custom BaseDomain
	testConnect := getConnect(t, cli, siteNamespace, siteName)
	assert.Equal(t, "connect.connect-custom.com", testConnect.Spec.Url)

	// Verify Workbench uses site domain (not custom)
	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)
	assert.Equal(t, "workbench.example.com", testWorkbench.Spec.Url)
	// Verify DefaultRSConnectServer uses Connect's BaseDomain
	assert.Equal(t, "https://connect.connect-custom.com", testWorkbench.Spec.Config.RSession.DefaultRSConnectServer)

	// Verify PackageManager uses site domain (not custom)
	testPackageManager := getPackageManager(t, cli, siteNamespace, siteName)
	assert.Equal(t, "packagemanager.example.com", testPackageManager.Spec.Url)
}

func TestSiteReconciler_BaseDomainAllProducts(t *testing.T) {
	siteName := "base-domain-all-products"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	site.Spec.Domain = "example.com"
	site.Spec.Connect.DomainPrefix = "connect"
	site.Spec.Connect.BaseDomain = "connect-domain.com"
	site.Spec.Workbench.DomainPrefix = "workbench"
	site.Spec.Workbench.BaseDomain = "workbench-domain.com"
	site.Spec.PackageManager.DomainPrefix = "packagemanager"
	site.Spec.PackageManager.BaseDomain = "pm-domain.com"

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	// Verify all products use their custom BaseDomains
	testConnect := getConnect(t, cli, siteNamespace, siteName)
	assert.Equal(t, "connect.connect-domain.com", testConnect.Spec.Url)

	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)
	assert.Equal(t, "workbench.workbench-domain.com", testWorkbench.Spec.Url)
	// Verify DefaultRSConnectServer uses Connect's BaseDomain
	assert.Equal(t, "https://connect.connect-domain.com", testWorkbench.Spec.Config.RSession.DefaultRSConnectServer)

	testPackageManager := getPackageManager(t, cli, siteNamespace, siteName)
	assert.Equal(t, "packagemanager.pm-domain.com", testPackageManager.Spec.Url)
}

func TestSiteReconciler_BaseDomainWithCustomPrefix(t *testing.T) {
	siteName := "base-domain-custom-prefix"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	site.Spec.Domain = "example.com"
	site.Spec.Connect.DomainPrefix = "rsc"
	site.Spec.Connect.BaseDomain = "custom-domain.com"
	site.Spec.Workbench.DomainPrefix = "workbench"

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.Nil(t, err)

	// Verify custom prefix is preserved with BaseDomain
	testConnect := getConnect(t, cli, siteNamespace, siteName)
	assert.Equal(t, "rsc.custom-domain.com", testConnect.Spec.Url)

	// Verify Workbench's DefaultRSConnectServer uses custom prefix and BaseDomain
	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)
	assert.Equal(t, "https://rsc.custom-domain.com", testWorkbench.Spec.Config.RSession.DefaultRSConnectServer)
}

// TestSiteConnectDisableNeverEnabled verifies that setting enabled=false when Connect was
// never enabled is a no-op: no Connect CR is created.
func TestSiteConnectDisableNeverEnabled(t *testing.T) {
	siteName := "never-enabled-connect"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	enabled := false
	site.Spec.Connect.Enabled = &enabled

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.NoError(t, err)

	// Connect CR should NOT exist — disable with no prior enablement is a no-op
	connect := &v1beta1.Connect{}
	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, connect)
	assert.Error(t, err, "expected Connect CR to not exist when disabled without ever being enabled")
}

// TestSiteConnectSuspendAfterEnable verifies that setting enabled=false after Connect was running
// suspends the Connect CR (Suspended=true) rather than deleting it, preserving data.
// It also verifies that re-enabling clears Suspended and restores full reconciliation,
// confirming that reconcileConnect's full spec replace via controllerutil.CreateOrUpdate
// correctly overwrites Suspended=true back to nil.
func TestSiteConnectSuspendAfterEnable(t *testing.T) {
	siteName := "suspend-connect"
	siteNamespace := "posit-team"

	// Share a single fake environment across all reconcile passes.
	fakeClient := localtest.FakeTestEnv{}
	cli, scheme, log := fakeClient.Start(loadSchemes)
	rec := SiteReconciler{Client: cli, Scheme: scheme, Log: log}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: siteNamespace, Name: siteName}}

	// Pass 1: Connect enabled (default)
	site := defaultSite(siteName)
	_, err := rec.reconcileResources(context.TODO(), req, site)
	assert.NoError(t, err)

	connect := &v1beta1.Connect{}
	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, connect)
	assert.NoError(t, err, "Connect CR should exist after first reconcile")
	assert.Nil(t, connect.Spec.Suspended)

	// Pass 2: disable Connect without teardown
	enabled := false
	site.Spec.Connect.Enabled = &enabled
	_, err = rec.reconcileResources(context.TODO(), req, site)
	assert.NoError(t, err)

	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, connect)
	assert.NoError(t, err, "Connect CR should still exist when disabled without teardown")
	assert.NotNil(t, connect.Spec.Suspended)
	assert.True(t, *connect.Spec.Suspended)

	// Pass 3: re-enable Connect — reconcileConnect does a full spec replace via
	// controllerutil.CreateOrUpdate, so Suspended must be cleared back to nil.
	site.Spec.Connect.Enabled = nil
	_, err = rec.reconcileResources(context.TODO(), req, site)
	assert.NoError(t, err)

	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, connect)
	assert.NoError(t, err, "Connect CR should still exist after re-enable")
	assert.Nil(t, connect.Spec.Suspended, "Suspended should be cleared after re-enable")
}

// TestSiteConnectTeardown verifies that setting enabled=false + teardown=true causes the
// Connect CR to be deleted (triggering the destructive finalizer path).
// The CR must be pre-created to confirm it is actually deleted (not just absent from the start).
func TestSiteConnectTeardown(t *testing.T) {
	siteName := "teardown-connect"
	siteNamespace := "posit-team"

	fakeClient := localtest.FakeTestEnv{}
	cli, scheme, log := fakeClient.Start(loadSchemes)
	rec := SiteReconciler{Client: cli, Scheme: scheme, Log: log}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: siteNamespace, Name: siteName}}

	// Pass 1: establish a running Connect CR
	site := defaultSite(siteName)
	_, err := rec.reconcileResources(context.TODO(), req, site)
	assert.NoError(t, err)

	connect := &v1beta1.Connect{}
	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, connect)
	assert.NoError(t, err, "Connect CR should exist before teardown")

	// Pass 2: teardown
	enabled := false
	teardown := true
	site.Spec.Connect.Enabled = &enabled
	site.Spec.Connect.Teardown = &teardown
	_, err = rec.reconcileResources(context.TODO(), req, site)
	assert.NoError(t, err)

	// Connect CR should NOT exist after teardown
	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, connect)
	assert.Error(t, err, "Connect CR should not exist after teardown=true")
}

// TestSiteWorkbenchDisableNeverEnabled verifies that setting enabled=false when Workbench was
// never enabled is a no-op: no Workbench CR is created.
func TestSiteWorkbenchDisableNeverEnabled(t *testing.T) {
	siteName := "never-enabled-workbench"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	enabled := false
	site.Spec.Workbench.Enabled = &enabled

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.NoError(t, err)

	// Workbench CR should NOT exist — disable with no prior enablement is a no-op
	workbench := &v1beta1.Workbench{}
	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, workbench)
	assert.Error(t, err, "expected Workbench CR to not exist when disabled without ever being enabled")
}

// TestSiteWorkbenchSuspendAfterEnable verifies that setting enabled=false after Workbench was running
// suspends the Workbench CR (Suspended=true) rather than deleting it, preserving data.
// It also verifies that re-enabling clears Suspended and restores full reconciliation.
func TestSiteWorkbenchSuspendAfterEnable(t *testing.T) {
	siteName := "suspend-workbench"
	siteNamespace := "posit-team"

	// Share a single fake environment across all reconcile passes.
	fakeClient := localtest.FakeTestEnv{}
	cli, scheme, log := fakeClient.Start(loadSchemes)
	rec := SiteReconciler{Client: cli, Scheme: scheme, Log: log}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: siteNamespace, Name: siteName}}

	// Pass 1: Workbench enabled (default)
	site := defaultSite(siteName)
	_, err := rec.reconcileResources(context.TODO(), req, site)
	assert.NoError(t, err)

	workbench := &v1beta1.Workbench{}
	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, workbench)
	assert.NoError(t, err, "Workbench CR should exist after first reconcile")
	assert.Nil(t, workbench.Spec.Suspended)

	// Pass 2: disable Workbench without teardown — Suspended should be true
	enabled := false
	site.Spec.Workbench.Enabled = &enabled
	_, err = rec.reconcileResources(context.TODO(), req, site)
	assert.NoError(t, err)

	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, workbench)
	assert.NoError(t, err, "Workbench CR should still exist when disabled without teardown")
	assert.NotNil(t, workbench.Spec.Suspended)
	assert.True(t, *workbench.Spec.Suspended)

	// Pass 3: re-enable Workbench — Suspended should be cleared
	site.Spec.Workbench.Enabled = nil
	_, err = rec.reconcileResources(context.TODO(), req, site)
	assert.NoError(t, err)

	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, workbench)
	assert.NoError(t, err, "Workbench CR should still exist after re-enable")
	assert.Nil(t, workbench.Spec.Suspended, "Suspended should be cleared after re-enable")
}

// TestSiteWorkbenchTeardown verifies that setting enabled=false + teardown=true causes the
// Workbench CR to be deleted (triggering the destructive finalizer path).
func TestSiteWorkbenchTeardown(t *testing.T) {
	siteName := "teardown-workbench"
	siteNamespace := "posit-team"

	fakeClient := localtest.FakeTestEnv{}
	cli, scheme, log := fakeClient.Start(loadSchemes)
	rec := SiteReconciler{Client: cli, Scheme: scheme, Log: log}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: siteNamespace, Name: siteName}}

	// Pass 1: establish a running Workbench CR
	site := defaultSite(siteName)
	_, err := rec.reconcileResources(context.TODO(), req, site)
	assert.NoError(t, err)

	workbench := &v1beta1.Workbench{}
	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, workbench)
	assert.NoError(t, err, "Workbench CR should exist before teardown")

	// Pass 2: teardown
	enabled := false
	teardown := true
	site.Spec.Workbench.Enabled = &enabled
	site.Spec.Workbench.Teardown = &teardown
	_, err = rec.reconcileResources(context.TODO(), req, site)
	assert.NoError(t, err)

	// Workbench CR should NOT exist after teardown
	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, workbench)
	assert.Error(t, err, "Workbench CR should not exist after teardown=true")
}

// TestSitePackageManagerDisableNeverEnabled verifies that setting enabled=false when Package Manager was
// never enabled is a no-op: no PackageManager CR is created.
func TestSitePackageManagerDisableNeverEnabled(t *testing.T) {
	siteName := "never-enabled-pm"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	enabled := false
	site.Spec.PackageManager.Enabled = &enabled

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.NoError(t, err)

	// PackageManager CR should NOT exist — disable with no prior enablement is a no-op
	pm := &v1beta1.PackageManager{}
	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, pm)
	assert.Error(t, err, "expected PackageManager CR to not exist when disabled without ever being enabled")
}

// TestSitePackageManagerSuspendAfterEnable verifies that setting enabled=false after Package Manager was running
// suspends the PackageManager CR (Suspended=true) rather than deleting it, preserving data.
// It also verifies that re-enabling clears Suspended and restores full reconciliation.
func TestSitePackageManagerSuspendAfterEnable(t *testing.T) {
	siteName := "suspend-pm"
	siteNamespace := "posit-team"

	// Share a single fake environment across all reconcile passes.
	fakeClient := localtest.FakeTestEnv{}
	cli, scheme, log := fakeClient.Start(loadSchemes)
	rec := SiteReconciler{Client: cli, Scheme: scheme, Log: log}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: siteNamespace, Name: siteName}}

	// Pass 1: PackageManager enabled (default)
	site := defaultSite(siteName)
	_, err := rec.reconcileResources(context.TODO(), req, site)
	assert.NoError(t, err)

	pm := &v1beta1.PackageManager{}
	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, pm)
	assert.NoError(t, err, "PackageManager CR should exist after first reconcile")
	assert.Nil(t, pm.Spec.Suspended)

	// Pass 2: disable PackageManager without teardown — Suspended should be true
	enabled := false
	site.Spec.PackageManager.Enabled = &enabled
	_, err = rec.reconcileResources(context.TODO(), req, site)
	assert.NoError(t, err)

	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, pm)
	assert.NoError(t, err, "PackageManager CR should still exist when disabled without teardown")
	assert.NotNil(t, pm.Spec.Suspended)
	assert.True(t, *pm.Spec.Suspended)

	// Pass 3: re-enable PackageManager — Suspended should be cleared
	site.Spec.PackageManager.Enabled = nil
	_, err = rec.reconcileResources(context.TODO(), req, site)
	assert.NoError(t, err)

	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, pm)
	assert.NoError(t, err, "PackageManager CR should still exist after re-enable")
	assert.Nil(t, pm.Spec.Suspended, "Suspended should be cleared after re-enable")
}

// TestSitePackageManagerTeardown verifies that setting enabled=false + teardown=true causes the
// PackageManager CR to be deleted (triggering the destructive finalizer path).
func TestSitePackageManagerTeardown(t *testing.T) {
	siteName := "teardown-pm"
	siteNamespace := "posit-team"

	fakeClient := localtest.FakeTestEnv{}
	cli, scheme, log := fakeClient.Start(loadSchemes)
	rec := SiteReconciler{Client: cli, Scheme: scheme, Log: log}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: siteNamespace, Name: siteName}}

	// Pass 1: establish a running PackageManager CR
	site := defaultSite(siteName)
	_, err := rec.reconcileResources(context.TODO(), req, site)
	assert.NoError(t, err)

	pm := &v1beta1.PackageManager{}
	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, pm)
	assert.NoError(t, err, "PackageManager CR should exist before teardown")

	// Pass 2: teardown
	enabled := false
	teardown := true
	site.Spec.PackageManager.Enabled = &enabled
	site.Spec.PackageManager.Teardown = &teardown
	_, err = rec.reconcileResources(context.TODO(), req, site)
	assert.NoError(t, err)

	// PackageManager CR should NOT exist after teardown
	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, pm)
	assert.Error(t, err, "PackageManager CR should not exist after teardown=true")
}

// TestSiteChronicleDisableNeverEnabled verifies that setting enabled=false when Chronicle was
// never enabled is a no-op: no Chronicle CR is created.
func TestSiteChronicleDisableNeverEnabled(t *testing.T) {
	siteName := "never-enabled-chronicle"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	enabled := false
	site.Spec.Chronicle.Enabled = &enabled

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	assert.NoError(t, err)

	// Chronicle CR should NOT exist — disable with no prior enablement is a no-op
	chronicle := &v1beta1.Chronicle{}
	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, chronicle)
	assert.Error(t, err, "expected Chronicle CR to not exist when disabled without ever being enabled")
}

// TestSiteChronicleSuspendAfterEnable verifies that setting enabled=false after Chronicle was running
// suspends the Chronicle CR (Suspended=true) rather than deleting it, preserving data.
// It also verifies that re-enabling clears Suspended and restores full reconciliation.
func TestSiteChronicleSuspendAfterEnable(t *testing.T) {
	siteName := "suspend-chronicle"
	siteNamespace := "posit-team"

	// Share a single fake environment across all reconcile passes.
	fakeClient := localtest.FakeTestEnv{}
	cli, scheme, log := fakeClient.Start(loadSchemes)
	rec := SiteReconciler{Client: cli, Scheme: scheme, Log: log}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: siteNamespace, Name: siteName}}

	// Pass 1: Chronicle enabled (default)
	site := defaultSite(siteName)
	_, err := rec.reconcileResources(context.TODO(), req, site)
	assert.NoError(t, err)

	chronicle := &v1beta1.Chronicle{}
	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, chronicle)
	assert.NoError(t, err, "Chronicle CR should exist after first reconcile")
	assert.Nil(t, chronicle.Spec.Suspended)

	// Pass 2: disable Chronicle without teardown — Suspended should be true
	enabled := false
	site.Spec.Chronicle.Enabled = &enabled
	_, err = rec.reconcileResources(context.TODO(), req, site)
	assert.NoError(t, err)

	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, chronicle)
	assert.NoError(t, err, "Chronicle CR should still exist when disabled without teardown")
	assert.NotNil(t, chronicle.Spec.Suspended)
	assert.True(t, *chronicle.Spec.Suspended)

	// Pass 3: re-enable Chronicle — Suspended should be cleared
	site.Spec.Chronicle.Enabled = nil
	_, err = rec.reconcileResources(context.TODO(), req, site)
	assert.NoError(t, err)

	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, chronicle)
	assert.NoError(t, err, "Chronicle CR should still exist after re-enable")
	assert.Nil(t, chronicle.Spec.Suspended, "Suspended should be cleared after re-enable")
}

// TestSiteChronicleTeardown verifies that setting enabled=false + teardown=true causes the
// Chronicle CR to be deleted (triggering the destructive finalizer path).
func TestSiteChronicleTeardown(t *testing.T) {
	siteName := "teardown-chronicle"
	siteNamespace := "posit-team"

	fakeClient := localtest.FakeTestEnv{}
	cli, scheme, log := fakeClient.Start(loadSchemes)
	rec := SiteReconciler{Client: cli, Scheme: scheme, Log: log}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: siteNamespace, Name: siteName}}

	// Pass 1: establish a running Chronicle CR
	site := defaultSite(siteName)
	_, err := rec.reconcileResources(context.TODO(), req, site)
	assert.NoError(t, err)

	chronicle := &v1beta1.Chronicle{}
	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, chronicle)
	assert.NoError(t, err, "Chronicle CR should exist before teardown")

	// Pass 2: teardown
	enabled := false
	teardown := true
	site.Spec.Chronicle.Enabled = &enabled
	site.Spec.Chronicle.Teardown = &teardown
	_, err = rec.reconcileResources(context.TODO(), req, site)
	assert.NoError(t, err)

	// Chronicle CR should NOT exist after teardown
	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, chronicle)
	assert.Error(t, err, "Chronicle CR should not exist after teardown=true")
}

// TestSiteTeardownIgnoredWhileEnabled verifies that setting teardown=true while a product is
// still enabled (or defaults to enabled) is a no-op: no CRs are deleted.
// This guards the warning-path guard in reconcileResources against accidental removal.
func TestSiteTeardownIgnoredWhileEnabled(t *testing.T) {
	siteName := "teardown-while-enabled"
	siteNamespace := "posit-team"

	fakeClient := localtest.FakeTestEnv{}
	cli, scheme, log := fakeClient.Start(loadSchemes)
	rec := SiteReconciler{Client: cli, Scheme: scheme, Log: log}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: siteNamespace, Name: siteName}}

	// Pass 1: establish running CRs for all three products
	site := defaultSite(siteName)
	_, err := rec.reconcileResources(context.TODO(), req, site)
	assert.NoError(t, err)

	workbench := &v1beta1.Workbench{}
	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, workbench)
	assert.NoError(t, err, "Workbench CR should exist after first reconcile")

	pm := &v1beta1.PackageManager{}
	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, pm)
	assert.NoError(t, err, "PackageManager CR should exist after first reconcile")

	chronicle := &v1beta1.Chronicle{}
	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, chronicle)
	assert.NoError(t, err, "Chronicle CR should exist after first reconcile")

	// Pass 2: set teardown=true but leave enabled=true (default) — should be a no-op
	teardown := true
	site.Spec.Workbench.Teardown = &teardown
	site.Spec.PackageManager.Teardown = &teardown
	site.Spec.Chronicle.Teardown = &teardown
	_, err = rec.reconcileResources(context.TODO(), req, site)
	assert.NoError(t, err)

	// All CRs should still exist — teardown while enabled is a no-op
	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, workbench)
	assert.NoError(t, err, "Workbench CR should still exist: teardown has no effect while enabled=true")

	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, pm)
	assert.NoError(t, err, "PackageManager CR should still exist: teardown has no effect while enabled=true")

	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, chronicle)
	assert.NoError(t, err, "Chronicle CR should still exist: teardown has no effect while enabled=true")
}

// TestSiteReadyWithDisabledProducts verifies that a Site can be Ready when all
// products are explicitly disabled (enabled: false), since disabled products don't
// create CRs and therefore shouldn't block site readiness.
func TestSiteReadyWithDisabledProducts(t *testing.T) {
	siteName := "ready-with-disabled-products"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)

	// Disable all products so none create CRs that would block readiness
	connectEnabled := false
	workbenchEnabled := false
	pmEnabled := false
	chronicleEnabled := false
	flightdeckEnabled := false
	site.Spec.Connect.Enabled = &connectEnabled
	site.Spec.Workbench.Enabled = &workbenchEnabled
	site.Spec.PackageManager.Enabled = &pmEnabled
	site.Spec.Chronicle.Enabled = &chronicleEnabled
	site.Spec.Flightdeck.Enabled = &flightdeckEnabled

	// Use shared fake client to run multiple reconcile passes
	fakeClient := localtest.FakeTestEnv{}
	cli, scheme, log := fakeClient.Start(loadSchemes)
	rec := SiteReconciler{Client: cli, Scheme: scheme, Log: log}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: siteNamespace, Name: siteName}}

	// Create the Site
	err := cli.Create(context.TODO(), site)
	assert.NoError(t, err)

	// Run initial reconcile
	_, err = rec.Reconcile(context.TODO(), req)
	assert.NoError(t, err)

	// Fetch the Site to check its status
	fetchedSite := &v1beta1.Site{}
	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, fetchedSite)
	assert.NoError(t, err)

	// Verify per-product readiness for disabled products
	assert.True(t, fetchedSite.Status.ConnectReady, "ConnectReady should be true when Connect is disabled")
	assert.True(t, fetchedSite.Status.WorkbenchReady, "WorkbenchReady should be true when Workbench is disabled")
	assert.True(t, fetchedSite.Status.PackageManagerReady, "PackageManagerReady should be true when PackageManager is disabled")

	// Verify aggregate site readiness - the main goal of the fix
	assert.True(t, status.IsReady(fetchedSite.Status.Conditions), "site should be Ready when all required products are disabled")

	// Verify CRs do NOT exist for disabled products
	connect := &v1beta1.Connect{}
	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, connect)
	assert.Error(t, err, "Connect CR should not exist when disabled")

	workbench := &v1beta1.Workbench{}
	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, workbench)
	assert.Error(t, err, "Workbench CR should not exist when disabled")

	pm := &v1beta1.PackageManager{}
	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, pm)
	assert.Error(t, err, "PackageManager CR should not exist when disabled")
}

// TestSiteNilEnabledMissingCR is a regression test verifying that when Enabled=nil (the default)
// and the product CR does not exist, the product is NOT treated as ready. This guards against
// future refactors that might accidentally collapse the nil and false cases.
func TestSiteNilEnabledMissingCR(t *testing.T) {
	siteName := "nil-enabled-missing-cr"
	siteNamespace := "posit-team"

	fakeClient := localtest.FakeTestEnv{}
	cli, scheme, log := fakeClient.Start(loadSchemes)
	rec := SiteReconciler{Client: cli, Scheme: scheme, Log: log}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: siteNamespace, Name: siteName}}

	// site with Connect.Enabled = nil (default: not set)
	site := defaultSite(siteName)
	// Connect.Enabled is nil — product is expected but CR does not yet exist

	err := rec.aggregateChildStatus(context.TODO(), req, site)
	assert.NoError(t, err)

	assert.False(t, site.Status.ConnectReady, "ConnectReady should be false when Enabled=nil and Connect CR does not exist")
	assert.False(t, site.Status.WorkbenchReady, "WorkbenchReady should be false when Enabled=nil and Workbench CR does not exist")
	assert.False(t, site.Status.PackageManagerReady, "PackageManagerReady should be false when Enabled=nil and PackageManager CR does not exist")
}

// TestSiteReadyWithDisabledFlightdeck verifies that FlightdeckReady=true when Flightdeck is
// explicitly disabled (Enabled=false), and that the site is Ready when all products including
// Chronicle are also disabled.
func TestSiteReadyWithDisabledFlightdeck(t *testing.T) {
	siteName := "disabled-flightdeck"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)

	// Disable all products so none create CRs that would block readiness
	connectEnabled := false
	workbenchEnabled := false
	pmEnabled := false
	chronicleEnabled := false
	flightdeckEnabled := false
	site.Spec.Connect.Enabled = &connectEnabled
	site.Spec.Workbench.Enabled = &workbenchEnabled
	site.Spec.PackageManager.Enabled = &pmEnabled
	site.Spec.Chronicle.Enabled = &chronicleEnabled
	site.Spec.Flightdeck.Enabled = &flightdeckEnabled

	fakeClient := localtest.FakeTestEnv{}
	cli, scheme, log := fakeClient.Start(loadSchemes)
	rec := SiteReconciler{Client: cli, Scheme: scheme, Log: log}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: siteNamespace, Name: siteName}}

	err := cli.Create(context.TODO(), site)
	assert.NoError(t, err)

	_, err = rec.Reconcile(context.TODO(), req)
	assert.NoError(t, err)

	fetchedSite := &v1beta1.Site{}
	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, fetchedSite)
	assert.NoError(t, err)

	assert.True(t, fetchedSite.Status.FlightdeckReady, "FlightdeckReady should be true when Flightdeck is disabled")
	assert.True(t, status.IsReady(fetchedSite.Status.Conditions), "site should be Ready when all products are disabled")
}

// errorGetClient wraps a client.Client and injects a fixed error for Get calls on a specific type.
type errorGetClient struct {
	client.Client
	errForType func(obj client.Object) error
}

func (c *errorGetClient) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	if c.errForType != nil {
		if err := c.errForType(obj); err != nil {
			return err
		}
	}
	return c.Client.Get(ctx, key, obj, opts...)
}

// TestAggregateChildStatusContinuesOnTransientError verifies that when one product returns a
// transient API error, aggregateChildStatus still evaluates all remaining products and returns
// the error at the end (rather than returning early with stale status for the other products).
func TestAggregateChildStatusContinuesOnTransientError(t *testing.T) {
	siteName := "transient-error-site"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)

	transientErr := fmt.Errorf("transient server error")

	fakeClient := localtest.FakeTestEnv{}
	baseCli, scheme, log := fakeClient.Start(loadSchemes)

	// Inject a transient error for Connect Get calls only
	errCli := &errorGetClient{
		Client: baseCli,
		errForType: func(obj client.Object) error {
			if _, ok := obj.(*v1beta1.Connect); ok {
				return transientErr
			}
			return nil
		},
	}

	rec := SiteReconciler{Client: errCli, Scheme: scheme, Log: log}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: siteNamespace, Name: siteName}}

	err := rec.aggregateChildStatus(context.TODO(), req, site)

	// Error should be propagated
	assert.Error(t, err, "transient API error should be returned")
	assert.ErrorContains(t, err, "fetching Connect for status aggregation")

	// All products should have been evaluated (not left stale): remaining products have no CRs
	// so they fall into the NotFound path and are set to false (Enabled=nil means expected but missing).
	assert.False(t, site.Status.ConnectReady, "ConnectReady should be false on transient error")
	assert.False(t, site.Status.WorkbenchReady, "WorkbenchReady should be false when CR missing")
	assert.False(t, site.Status.PackageManagerReady, "PackageManagerReady should be false when CR missing")
}

// TestSiteOptionalComponentsNilEnabledNoCR verifies that Chronicle and Flightdeck with Enabled=nil
// and no CR present are treated as not ready (Enabled=nil means enabled via checkBool,
// so the CR is expected but missing → not ready yet).
func TestSiteOptionalComponentsNilEnabledNoCR(t *testing.T) {
	siteName := "optional-nil-no-cr"
	siteNamespace := "posit-team"

	fakeClient := localtest.FakeTestEnv{}
	cli, scheme, log := fakeClient.Start(loadSchemes)
	rec := SiteReconciler{Client: cli, Scheme: scheme, Log: log}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: siteNamespace, Name: siteName}}

	// Enabled=nil (default) — no Chronicle or Flightdeck CRs pre-created
	site := defaultSite(siteName)
	// Chronicle.Enabled and Flightdeck.Enabled are nil by default

	err := rec.aggregateChildStatus(context.TODO(), req, site)
	assert.NoError(t, err)

	assert.False(t, site.Status.ChronicleReady, "ChronicleReady should be false when Enabled=nil and no CR exists (CR expected but missing)")
	assert.False(t, site.Status.FlightdeckReady, "FlightdeckReady should be false when Enabled=nil and no CR exists (CR expected but missing)")
}

// TestSiteOptionalComponentsNilEnabledWithCR verifies that when Enabled=nil but a CR already
// exists (e.g., mid-teardown after disabling), readiness is derived from the CR conditions rather
// than unconditionally set to true.
func TestSiteOptionalComponentsNilEnabledWithCR(t *testing.T) {
	siteName := "optional-nil-with-cr"
	siteNamespace := "posit-team"

	fakeClient := localtest.FakeTestEnv{}
	cli, scheme, log := fakeClient.Start(loadSchemes)
	rec := SiteReconciler{Client: cli, Scheme: scheme, Log: log}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: siteNamespace, Name: siteName}}

	// Pre-create Chronicle CR (not ready — no Ready condition set)
	chronicle := &v1beta1.Chronicle{
		ObjectMeta: metav1.ObjectMeta{Namespace: siteNamespace, Name: siteName},
	}
	err := cli.Create(context.TODO(), chronicle)
	require.NoError(t, err)

	// Pre-create Flightdeck CR (not ready — no Ready condition set)
	flightdeck := &v1beta1.Flightdeck{
		ObjectMeta: metav1.ObjectMeta{Namespace: siteNamespace, Name: siteName},
	}
	err = cli.Create(context.TODO(), flightdeck)
	require.NoError(t, err)

	// Enabled=nil — CRs exist (simulating transition/teardown)
	site := defaultSite(siteName)

	err = rec.aggregateChildStatus(context.TODO(), req, site)
	assert.NoError(t, err)

	// CRs exist but have no Ready condition → IsReady returns false
	assert.False(t, site.Status.ChronicleReady, "ChronicleReady should reflect CR conditions, not be unconditionally true when CR exists")
	assert.False(t, site.Status.FlightdeckReady, "FlightdeckReady should reflect CR conditions, not be unconditionally true when CR exists")
}

// TestAggregateChildStatusDisabledWithExistingCR verifies that when a product is explicitly
// disabled (Enabled=false) but the CR still exists (e.g. suspended), aggregateChildStatus
// treats it as ready from the Site's perspective.
func TestAggregateChildStatusDisabledWithExistingCR(t *testing.T) {
	siteName := "disabled-with-cr"
	siteNamespace := "posit-team"

	fakeClient := localtest.FakeTestEnv{}
	cli, scheme, log := fakeClient.Start(loadSchemes)
	rec := SiteReconciler{Client: cli, Scheme: scheme, Log: log}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: siteNamespace, Name: siteName}}

	// Pre-create Connect CR with suspended status (simulates disabled state)
	connect := &v1beta1.Connect{
		ObjectMeta: metav1.ObjectMeta{Namespace: siteNamespace, Name: siteName},
	}
	require.NoError(t, cli.Create(context.TODO(), connect))
	status.SetReady(&connect.Status.Conditions, 0, metav1.ConditionFalse, status.ReasonSuspended, "Product is suspended")
	require.NoError(t, cli.Status().Update(context.TODO(), connect))

	// Pre-create Chronicle CR with suspended status
	chronicle := &v1beta1.Chronicle{
		ObjectMeta: metav1.ObjectMeta{Namespace: siteNamespace, Name: siteName},
	}
	require.NoError(t, cli.Create(context.TODO(), chronicle))
	status.SetReady(&chronicle.Status.Conditions, 0, metav1.ConditionFalse, status.ReasonSuspended, "Product is suspended")
	require.NoError(t, cli.Status().Update(context.TODO(), chronicle))

	site := defaultSite(siteName)
	// Explicitly disable Connect and Chronicle
	site.Spec.Connect.Enabled = ptr.To(false)
	site.Spec.Chronicle.Enabled = ptr.To(false)

	err := rec.aggregateChildStatus(context.TODO(), req, site)
	assert.NoError(t, err)

	// Disabled products with existing CRs should be treated as ready
	assert.True(t, site.Status.ConnectReady, "ConnectReady should be true when explicitly disabled, even if CR exists")
	assert.True(t, site.Status.ChronicleReady, "ChronicleReady should be true when explicitly disabled, even if CR exists")

	// Products with Enabled=nil (default, not disabled) and no CR should be not ready
	assert.False(t, site.Status.WorkbenchReady, "WorkbenchReady should be false when Enabled=nil and no CR")
	assert.False(t, site.Status.PackageManagerReady, "PackageManagerReady should be false when Enabled=nil and no CR")
}

// TestSiteFlightdeckDisableReenableCycle verifies that Flightdeck CR is deleted when disabled
// and recreated when re-enabled.
func TestSiteFlightdeckDisableReenableCycle(t *testing.T) {
	siteName := "flightdeck-cycle"
	siteNamespace := "posit-team"

	fakeClient := localtest.FakeTestEnv{}
	cli, scheme, log := fakeClient.Start(loadSchemes)
	rec := SiteReconciler{Client: cli, Scheme: scheme, Log: log}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: siteNamespace, Name: siteName}}

	// Create site with Flightdeck enabled (default)
	site := defaultSite(siteName)
	require.NoError(t, cli.Create(context.TODO(), site))

	// First reconcile: Flightdeck CR should be created
	_, err := rec.Reconcile(context.TODO(), req)
	assert.NoError(t, err)

	fd := &v1beta1.Flightdeck{}
	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, fd)
	assert.NoError(t, err, "Flightdeck CR should exist after initial reconcile")

	// Disable Flightdeck
	fetchedSite := &v1beta1.Site{}
	require.NoError(t, cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, fetchedSite))
	fetchedSite.Spec.Flightdeck.Enabled = ptr.To(false)
	require.NoError(t, cli.Update(context.TODO(), fetchedSite))

	// Reconcile with Flightdeck disabled
	_, err = rec.Reconcile(context.TODO(), req)
	assert.NoError(t, err)

	// Flightdeck CR should be deleted
	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, fd)
	assert.Error(t, err, "Flightdeck CR should not exist after disabling")

	// Verify FlightdeckReady is true for disabled product
	fetchedSite = &v1beta1.Site{}
	require.NoError(t, cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, fetchedSite))
	assert.True(t, fetchedSite.Status.FlightdeckReady, "FlightdeckReady should be true when Flightdeck is disabled")

	// Re-enable Flightdeck
	fetchedSite.Spec.Flightdeck.Enabled = nil
	require.NoError(t, cli.Update(context.TODO(), fetchedSite))

	// Reconcile with Flightdeck re-enabled
	_, err = rec.Reconcile(context.TODO(), req)
	assert.NoError(t, err)

	// Flightdeck CR should be recreated
	fd = &v1beta1.Flightdeck{}
	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, fd)
	assert.NoError(t, err, "Flightdeck CR should be recreated after re-enabling")
}

func TestSiteWorkbenchSessionImageLabels(t *testing.T) {
	siteName := "session-image-labels"
	siteNamespace := "posit-team"

	site := defaultSite(siteName)
	site.Spec.Workbench.DefaultSessionImage = "registry.io/session:default::Default Session"
	site.Spec.Workbench.ExtraSessionImages = []string{
		"registry.io/session:gpu::GPU Session",
		"registry.io/session:plain",
	}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	require.Nil(t, err)

	// container-images keeps the labels so the picker shows friendly names; default-container-image is bare
	testWorkbench := getWorkbench(t, cli, siteNamespace, siteName)
	profile := testWorkbench.Spec.Config.WorkbenchProfilesConfig.LauncherKubernetesProfiles["*"]
	assert.Equal(t, []string{
		"registry.io/session:default::Default Session",
		"registry.io/session:gpu::GPU Session",
		"registry.io/session:plain",
	}, profile.ContainerImages)
	assert.Equal(t, "registry.io/session:default", profile.DefaultContainerImage)

	cm, err := testWorkbench.Spec.Config.GenerateConfigmap()
	require.Nil(t, err)
	profilesConf := cm["launcher.kubernetes.profiles.conf"]
	assert.Contains(t, profilesConf, "container-images=registry.io/session:default::Default Session,registry.io/session:gpu::GPU Session,registry.io/session:plain")
	assert.Contains(t, profilesConf, "default-container-image=registry.io/session:default\n")

	// the prepull daemonset must only reference bare image refs
	ds := &appsv1.DaemonSet{}
	err = cli.Get(context.TODO(), client.ObjectKey{Name: siteName + "-prepull", Namespace: siteNamespace}, ds)
	require.Nil(t, err)
	images := []string{}
	for _, c := range ds.Spec.Template.Spec.InitContainers {
		assert.NotContains(t, c.Image, "::")
		images = append(images, c.Image)
	}
	assert.Contains(t, images, "registry.io/session:default")
	assert.Contains(t, images, "registry.io/session:gpu")
	assert.Contains(t, images, "registry.io/session:plain")
}

// resourceProfileAccessSite returns a Site with fixed images so the rendered profiles.conf is fully predictable
func resourceProfileAccessSite(name string) *v1beta1.Site {
	site := defaultSite(name)
	site.Spec.Workbench.Image = "registry.io/workbench:1"
	site.Spec.Workbench.DefaultSessionImage = "registry.io/session:1"
	return site
}

func renderWorkbenchConfig(t *testing.T, cli client.Client, siteNamespace, siteName string) map[string]string {
	t.Helper()
	wb := getWorkbench(t, cli, siteNamespace, siteName)
	cm, err := wb.Spec.Config.GenerateConfigmap()
	require.NoError(t, err)
	return cm
}

// TestSiteWorkbenchResourceProfileAccessUnsetIsUnchanged pins the profiles.conf and resources.conf rendered for a
// Site that does not set resourceProfileAccess, so the feature cannot change existing Sites.
func TestSiteWorkbenchResourceProfileAccessUnsetIsUnchanged(t *testing.T) {
	siteNamespace := "posit-team"

	t.Run("default profiles", func(t *testing.T) {
		siteName := "rpa-unset-default"
		cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, resourceProfileAccessSite(siteName))
		require.NoError(t, err)

		wb := getWorkbench(t, cli, siteNamespace, siteName)
		assert.Nil(t, wb.Spec.Config.LauncherKubernetesProfilesOrder)
		assert.Len(t, wb.Spec.Config.LauncherKubernetesProfiles, 1)

		cm := renderWorkbenchConfig(t, cli, siteNamespace, siteName)
		assert.Equal(t, `
[*]
container-images=registry.io/session:1
default-container-image=registry.io/session:1
allow-unknown-images=1
cpu-request-ratio=0.6
memory-request-ratio=0.8
resource-profiles=default,medium,zz-large
allow-custom-resources=0
`, cm["launcher.kubernetes.profiles.conf"])
		assert.Equal(t, `
[default]
name=Small
cpus=1
mem-mb=2000

[medium]
name=Medium
cpus=2
mem-mb=4000

[zz-large]
name=Large
cpus=4
mem-mb=8000
`, cm["launcher.kubernetes.resources.conf"])
	})

	t.Run("custom profiles and ratios", func(t *testing.T) {
		siteName := "rpa-unset-custom"
		site := resourceProfileAccessSite(siteName)
		site.Spec.Workbench.ExtraSessionImages = []string{"registry.io/session:gpu::GPU"}
		site.Spec.Workbench.ExperimentalFeatures = &v1beta1.InternalWorkbenchExperimentalFeatures{
			CpuRequestRatio:    "0.5",
			MemoryRequestRatio: "0.75",
			ResourceProfiles: map[string]*v1beta1.WorkbenchLauncherKubernetesResourcesConfigSection{
				"default": {Name: "Small", Cpus: "1", MemMb: "2048"},
				"large":   {Name: "Large", Cpus: "4", MemMb: "16384", PlacementConstraints: "node-type=large"},
				"gpu":     {Name: "GPU", Cpus: "8", MemMb: "32768", NvidiaGpus: "1", PlacementConstraints: "node-type=gpu"},
			},
		}
		cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
		require.NoError(t, err)

		wb := getWorkbench(t, cli, siteNamespace, siteName)
		assert.Nil(t, wb.Spec.Config.LauncherKubernetesProfilesOrder)
		assert.Len(t, wb.Spec.Config.LauncherKubernetesProfiles, 1)

		cm := renderWorkbenchConfig(t, cli, siteNamespace, siteName)
		assert.Equal(t, `
[*]
container-images=registry.io/session:1,registry.io/session:gpu::GPU
default-container-image=registry.io/session:1
allow-unknown-images=1
placement-constraints=node-type=gpu,node-type=large
cpu-request-ratio=0.5
memory-request-ratio=0.75
resource-profiles=default,gpu,large
allow-custom-resources=0
`, cm["launcher.kubernetes.profiles.conf"])
		assert.Equal(t, `
[default]
name=Small
cpus=1
mem-mb=2048

[large]
name=Large
cpus=4
mem-mb=16384
placement-constraints=node-type=large

[gpu]
name=GPU
cpus=8
mem-mb=32768
nvidia-gpus=1
placement-constraints=node-type=gpu
`, cm["launcher.kubernetes.resources.conf"])
	})

	t.Run("empty list", func(t *testing.T) {
		siteName := "rpa-empty"
		site := resourceProfileAccessSite(siteName)
		site.Spec.Workbench.ExperimentalFeatures = &v1beta1.InternalWorkbenchExperimentalFeatures{
			ResourceProfileAccess: []v1beta1.WorkbenchResourceProfileAccess{},
		}
		cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
		require.NoError(t, err)

		wb := getWorkbench(t, cli, siteNamespace, siteName)
		assert.Nil(t, wb.Spec.Config.LauncherKubernetesProfilesOrder)
		assert.Len(t, wb.Spec.Config.LauncherKubernetesProfiles, 1)
		cm := renderWorkbenchConfig(t, cli, siteNamespace, siteName)
		assert.Contains(t, cm["launcher.kubernetes.profiles.conf"], "resource-profiles=default,medium,zz-large\n")
	})
}

func TestSiteWorkbenchResourceProfileAccess(t *testing.T) {
	siteName := "rpa-example"
	siteNamespace := "posit-team"

	site := resourceProfileAccessSite(siteName)
	site.Spec.Workbench.ExperimentalFeatures = &v1beta1.InternalWorkbenchExperimentalFeatures{
		CpuRequestRatio:    "0.5",
		MemoryRequestRatio: "0.75",
		ResourceProfiles: map[string]*v1beta1.WorkbenchLauncherKubernetesResourcesConfigSection{
			"default": {Name: "Small", Cpus: "1", MemMb: "2048", PlacementConstraints: "pool=default"},
			"large":   {Name: "Large", Cpus: "4", MemMb: "16384", PlacementConstraints: "pool=large"},
			"xl":      {Name: "XL", Cpus: "16", MemMb: "65536", PlacementConstraints: "pool=xl"},
		},
		ResourceProfileAccess: []v1beta1.WorkbenchResourceProfileAccess{
			// users and groups are deliberately interleaved and out of alphabetical order
			{Match: "zed", ResourceProfiles: []string{"xl", "default"}},
			{Match: "*", ResourceProfiles: []string{"default"}},
			{Match: "@power-users", ResourceProfiles: []string{"default", "large", "xl"}},
			{Match: "alice", ResourceProfiles: []string{"large"}},
			{Match: "@it-admins", ResourceProfiles: []string{"xl", "large", "default"}},
		},
	}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	require.NoError(t, err)

	// the order must live in the Workbench CR spec so it survives the hop to the Workbench controller
	wb := getWorkbench(t, cli, siteNamespace, siteName)
	assert.Equal(t, []string{"@power-users", "@it-admins", "zed", "alice"}, wb.Spec.Config.LauncherKubernetesProfilesOrder)

	cm := renderWorkbenchConfig(t, cli, siteNamespace, siteName)
	profilesConf := cm["launcher.kubernetes.profiles.conf"]

	// "[*]" uses the "*" entry in user order; groups (list order) come before users (list order).
	// Generated sections copy allow-unknown-images and allow-custom-resources from "[*]" and carry the placement
	// constraints of their own profiles; images and ratios are only in "[*]".
	assert.Equal(t, `
[*]
container-images=registry.io/session:1
default-container-image=registry.io/session:1
allow-unknown-images=1
placement-constraints=pool=default
cpu-request-ratio=0.5
memory-request-ratio=0.75
resource-profiles=default
allow-custom-resources=0

[@power-users]
allow-unknown-images=1
placement-constraints=pool=default,pool=large,pool=xl
resource-profiles=default,large,xl
allow-custom-resources=0

[@it-admins]
allow-unknown-images=1
placement-constraints=pool=xl,pool=large,pool=default
resource-profiles=xl,large,default
allow-custom-resources=0

[zed]
allow-unknown-images=1
placement-constraints=pool=xl,pool=default
resource-profiles=xl,default
allow-custom-resources=0

[alice]
allow-unknown-images=1
placement-constraints=pool=large
resource-profiles=large
allow-custom-resources=0
`, profilesConf)

	// resources.conf is unaffected by the access list
	assert.NotContains(t, cm["launcher.kubernetes.resources.conf"], "power-users")
}

func TestSiteWorkbenchResourceProfileAccessWithoutMatchAll(t *testing.T) {
	siteName := "rpa-no-match-all"
	siteNamespace := "posit-team"

	site := resourceProfileAccessSite(siteName)
	site.Spec.Workbench.ExperimentalFeatures = &v1beta1.InternalWorkbenchExperimentalFeatures{
		ResourceProfileAccess: []v1beta1.WorkbenchResourceProfileAccess{
			{Match: "@students", ResourceProfiles: []string{"default"}},
		},
	}

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	require.NoError(t, err)

	profilesConf := renderWorkbenchConfig(t, cli, siteNamespace, siteName)["launcher.kubernetes.profiles.conf"]
	// without a "*" entry, "[*]" keeps every profile in alphabetical order
	assert.Equal(t, `
[*]
container-images=registry.io/session:1
default-container-image=registry.io/session:1
allow-unknown-images=1
cpu-request-ratio=0.6
memory-request-ratio=0.8
resource-profiles=default,medium,zz-large
allow-custom-resources=0

[@students]
allow-unknown-images=1
resource-profiles=default
allow-custom-resources=0
`, profilesConf)
}

// TestSiteWorkbenchResourceProfileAccessClearsInheritedPlacementConstraints checks that a generated section whose
// profiles have no usable placement constraints clears the "[*]" constraints instead of inheriting them, and only then.
func TestSiteWorkbenchResourceProfileAccessClearsInheritedPlacementConstraints(t *testing.T) {
	siteNamespace := "posit-team"
	constrained := map[string]*v1beta1.WorkbenchLauncherKubernetesResourcesConfigSection{
		"default":       {Name: "Small", Cpus: "1", MemMb: "2048", PlacementConstraints: "pool:default"},
		"gpu":           {Name: "GPU", Cpus: "2", MemMb: "4096", PlacementConstraints: "pool:gpu"},
		"unconstrained": {Name: "Unconstrained", Cpus: "1", MemMb: "2048"},
		// The Workbench controller drops blank and malformed constraints, so these count as unconstrained
		"malformed": {Name: "Malformed", Cpus: "1", MemMb: "2048", PlacementConstraints: "pool gpu"},
		"blank":     {Name: "Blank", Cpus: "1", MemMb: "2048", PlacementConstraints: "  "},
	}
	unconstrained := map[string]*v1beta1.WorkbenchLauncherKubernetesResourcesConfigSection{
		"default": {Name: "Small", Cpus: "1", MemMb: "2048"},
		"large":   {Name: "Large", Cpus: "4", MemMb: "8192"},
	}

	tests := []struct {
		name     string
		profiles map[string]*v1beta1.WorkbenchLauncherKubernetesResourcesConfigSection
		access   []v1beta1.WorkbenchResourceProfileAccess
		want     string
	}{
		{
			// no "*" entry, so "[*]" offers every profile and its constraints
			name:     "inherited constraints are cleared",
			profiles: constrained,
			access: []v1beta1.WorkbenchResourceProfileAccess{
				{Match: "@interns", ResourceProfiles: []string{"unconstrained"}},
				{Match: "@staff", ResourceProfiles: []string{"default", "unconstrained"}},
			},
			want: `
[*]
container-images=registry.io/session:1
default-container-image=registry.io/session:1
allow-unknown-images=1
placement-constraints=pool:default,pool:gpu
cpu-request-ratio=0.6
memory-request-ratio=0.8
resource-profiles=blank,default,gpu,malformed,unconstrained
allow-custom-resources=0

[@interns]
allow-unknown-images=1
placement-constraints=
resource-profiles=unconstrained
allow-custom-resources=0

[@staff]
allow-unknown-images=1
placement-constraints=pool:default
resource-profiles=default,unconstrained
allow-custom-resources=0
`,
		},
		{
			name:     "blank or malformed constraints don't count",
			profiles: constrained,
			access: []v1beta1.WorkbenchResourceProfileAccess{
				{Match: "@typo", ResourceProfiles: []string{"malformed"}},
				{Match: "@blank", ResourceProfiles: []string{"blank"}},
			},
			want: `
[*]
container-images=registry.io/session:1
default-container-image=registry.io/session:1
allow-unknown-images=1
placement-constraints=pool:default,pool:gpu
cpu-request-ratio=0.6
memory-request-ratio=0.8
resource-profiles=blank,default,gpu,malformed,unconstrained
allow-custom-resources=0

[@typo]
allow-unknown-images=1
placement-constraints=
resource-profiles=malformed
allow-custom-resources=0

[@blank]
allow-unknown-images=1
placement-constraints=
resource-profiles=blank
allow-custom-resources=0
`,
		},
		{
			// "[*]" is unconstrained, but jdoe would inherit placement-constraints from "[@gpu]" if jdoe is in @gpu
			name:     "user section clears constraints it could inherit from a group",
			profiles: constrained,
			access: []v1beta1.WorkbenchResourceProfileAccess{
				{Match: "*", ResourceProfiles: []string{"unconstrained"}},
				{Match: "@gpu", ResourceProfiles: []string{"gpu"}},
				{Match: "jdoe", ResourceProfiles: []string{"unconstrained"}},
			},
			want: `
[*]
container-images=registry.io/session:1
default-container-image=registry.io/session:1
allow-unknown-images=1
cpu-request-ratio=0.6
memory-request-ratio=0.8
resource-profiles=unconstrained
allow-custom-resources=0

[@gpu]
allow-unknown-images=1
placement-constraints=pool:gpu
resource-profiles=gpu
allow-custom-resources=0

[jdoe]
allow-unknown-images=1
placement-constraints=
resource-profiles=unconstrained
allow-custom-resources=0
`,
		},
		{
			// for a user in both groups, "[@analysts]" wins resource-profiles but would inherit "[@gpu]"'s constraints
			name:     "later group section clears constraints it could inherit from an earlier one",
			profiles: constrained,
			access: []v1beta1.WorkbenchResourceProfileAccess{
				{Match: "*", ResourceProfiles: []string{"unconstrained"}},
				{Match: "@gpu", ResourceProfiles: []string{"gpu"}},
				{Match: "@analysts", ResourceProfiles: []string{"unconstrained"}},
			},
			want: `
[*]
container-images=registry.io/session:1
default-container-image=registry.io/session:1
allow-unknown-images=1
cpu-request-ratio=0.6
memory-request-ratio=0.8
resource-profiles=unconstrained
allow-custom-resources=0

[@gpu]
allow-unknown-images=1
placement-constraints=pool:gpu
resource-profiles=gpu
allow-custom-resources=0

[@analysts]
allow-unknown-images=1
placement-constraints=
resource-profiles=unconstrained
allow-custom-resources=0
`,
		},
		{
			// the "*" entry decides what "[*]" offers, wherever it is in the list
			name:     "nothing to clear when the * entry is unconstrained",
			profiles: constrained,
			access: []v1beta1.WorkbenchResourceProfileAccess{
				{Match: "@interns", ResourceProfiles: []string{"unconstrained"}},
				{Match: "*", ResourceProfiles: []string{"unconstrained"}},
			},
			want: `
[*]
container-images=registry.io/session:1
default-container-image=registry.io/session:1
allow-unknown-images=1
cpu-request-ratio=0.6
memory-request-ratio=0.8
resource-profiles=unconstrained
allow-custom-resources=0

[@interns]
allow-unknown-images=1
resource-profiles=unconstrained
allow-custom-resources=0
`,
		},
		{
			name:     "nothing to clear without constraints",
			profiles: unconstrained,
			access: []v1beta1.WorkbenchResourceProfileAccess{
				{Match: "@interns", ResourceProfiles: []string{"default"}},
			},
			want: `
[*]
container-images=registry.io/session:1
default-container-image=registry.io/session:1
allow-unknown-images=1
cpu-request-ratio=0.6
memory-request-ratio=0.8
resource-profiles=default,large
allow-custom-resources=0

[@interns]
allow-unknown-images=1
resource-profiles=default
allow-custom-resources=0
`,
		},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			siteName := fmt.Sprintf("rpa-placement-%d", i)
			site := resourceProfileAccessSite(siteName)
			site.Spec.Workbench.ExperimentalFeatures = &v1beta1.InternalWorkbenchExperimentalFeatures{
				ResourceProfiles:      tt.profiles,
				ResourceProfileAccess: tt.access,
			}

			cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
			require.NoError(t, err)
			cm := renderWorkbenchConfig(t, cli, siteNamespace, siteName)
			assert.Equal(t, tt.want, cm["launcher.kubernetes.profiles.conf"])
		})
	}
}

func TestSiteWorkbenchResourceProfileAccessValidation(t *testing.T) {
	siteNamespace := "posit-team"
	customProfiles := map[string]*v1beta1.WorkbenchLauncherKubernetesResourcesConfigSection{
		"default": {Name: "Small", Cpus: "1", MemMb: "2048"},
		"large":   {Name: "Large", Cpus: "4", MemMb: "16384"},
	}

	tests := []struct {
		name     string
		profiles map[string]*v1beta1.WorkbenchLauncherKubernetesResourcesConfigSection
		access   []v1beta1.WorkbenchResourceProfileAccess
		errParts []string
	}{
		{
			name:     "unknown profile",
			profiles: customProfiles,
			access: []v1beta1.WorkbenchResourceProfileAccess{
				{Match: "*", ResourceProfiles: []string{"default"}},
				{Match: "@power-users", ResourceProfiles: []string{"default", "xl"}},
			},
			errParts: []string{"resourceProfileAccess[1]", `"@power-users"`, `unknown resource profile "xl"`, "default, large"},
		},
		{
			// "large" is a Site profile name, but the Site uses the defaults here
			name: "unknown profile against defaults",
			access: []v1beta1.WorkbenchResourceProfileAccess{
				{Match: "*", ResourceProfiles: []string{"large"}},
			},
			errParts: []string{`unknown resource profile "large"`, "default, medium, zz-large"},
		},
		{
			name:     "duplicate match",
			profiles: customProfiles,
			access: []v1beta1.WorkbenchResourceProfileAccess{
				{Match: "@power-users", ResourceProfiles: []string{"default"}},
				{Match: "@power-users", ResourceProfiles: []string{"large"}},
			},
			errParts: []string{"resourceProfileAccess[1]", `duplicate match "@power-users"`},
		},
		{
			name:     "empty match",
			profiles: customProfiles,
			access:   []v1beta1.WorkbenchResourceProfileAccess{{Match: "", ResourceProfiles: []string{"default"}}},
			errParts: []string{"match must not be empty"},
		},
		{
			name:     "bare group marker",
			profiles: customProfiles,
			access:   []v1beta1.WorkbenchResourceProfileAccess{{Match: "@", ResourceProfiles: []string{"default"}}},
			errParts: []string{"not a valid group name"},
		},
		{
			name:     "double group marker",
			profiles: customProfiles,
			access:   []v1beta1.WorkbenchResourceProfileAccess{{Match: "@@admins", ResourceProfiles: []string{"default"}}},
			errParts: []string{"not a valid group name"},
		},
		{
			name:     "wildcard prefix",
			profiles: customProfiles,
			access:   []v1beta1.WorkbenchResourceProfileAccess{{Match: "*admins", ResourceProfiles: []string{"default"}}},
			errParts: []string{`match "*admins" must be exactly "*"`},
		},
		{
			name:     "double wildcard",
			profiles: customProfiles,
			access:   []v1beta1.WorkbenchResourceProfileAccess{{Match: "**", ResourceProfiles: []string{"default"}}},
			errParts: []string{`match "**" must be exactly "*"`},
		},
		{
			name:     "duplicate profile in entry",
			profiles: customProfiles,
			access: []v1beta1.WorkbenchResourceProfileAccess{
				{Match: "@power-users", ResourceProfiles: []string{"default", "large", "default"}},
			},
			errParts: []string{"resourceProfileAccess[0]", `duplicate resource profile "default"`},
		},
		{
			name:     "section-breaking match",
			profiles: customProfiles,
			access:   []v1beta1.WorkbenchResourceProfileAccess{{Match: "a]\n[b", ResourceProfiles: []string{"default"}}},
			errParts: []string{"must not contain whitespace or brackets"},
		},
		{
			name:     "empty profile list",
			profiles: customProfiles,
			access:   []v1beta1.WorkbenchResourceProfileAccess{{Match: "@power-users"}},
			errParts: []string{"resourceProfiles must not be empty"},
		},
	}

	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			siteName := fmt.Sprintf("rpa-invalid-%d", i)
			site := resourceProfileAccessSite(siteName)
			site.Spec.Workbench.ExperimentalFeatures = &v1beta1.InternalWorkbenchExperimentalFeatures{
				ResourceProfiles:      tt.profiles,
				ResourceProfileAccess: tt.access,
			}

			cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
			require.Error(t, err)
			for _, part := range tt.errParts {
				assert.ErrorContains(t, err, part)
			}

			// an invalid list never reaches a Workbench CR
			wb := &v1beta1.Workbench{}
			getErr := cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, wb)
			assert.Error(t, getErr)
		})
	}
}

// TestSiteWorkbenchResourceProfileAccessInvalidKeepsPreviousWorkbench checks that an invalid access list leaves the
// previously reconciled Workbench CR untouched and surfaces the error on the Site's conditions.
func TestSiteWorkbenchResourceProfileAccessInvalidKeepsPreviousWorkbench(t *testing.T) {
	siteName := "rpa-keep-previous"
	siteNamespace := "posit-team"
	key := client.ObjectKey{Name: siteName, Namespace: siteNamespace}

	cli, scheme, log := (&localtest.FakeTestEnv{}).Start(loadSchemes)
	rec := SiteReconciler{Client: cli, Scheme: scheme, Log: log}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: siteNamespace, Name: siteName}}

	site := resourceProfileAccessSite(siteName)
	site.Spec.Workbench.ExperimentalFeatures = &v1beta1.InternalWorkbenchExperimentalFeatures{
		ResourceProfileAccess: []v1beta1.WorkbenchResourceProfileAccess{
			{Match: "*", ResourceProfiles: []string{"default"}},
		},
	}
	require.NoError(t, cli.Create(context.TODO(), site))
	_, err := rec.Reconcile(context.TODO(), req)
	require.NoError(t, err)
	before := getWorkbench(t, cli, siteNamespace, siteName)

	fetched := &v1beta1.Site{}
	require.NoError(t, cli.Get(context.TODO(), key, fetched))
	fetched.Spec.Workbench.ExperimentalFeatures.ResourceProfileAccess = []v1beta1.WorkbenchResourceProfileAccess{
		{Match: "*", ResourceProfiles: []string{"does-not-exist"}},
	}
	require.NoError(t, cli.Update(context.TODO(), fetched))

	_, err = rec.Reconcile(context.TODO(), req)
	require.ErrorContains(t, err, `unknown resource profile "does-not-exist"`)

	// the last applied Workbench configuration is kept
	after := getWorkbench(t, cli, siteNamespace, siteName)
	assert.Equal(t, before.ResourceVersion, after.ResourceVersion)
	assert.Equal(t, []string{"default"}, after.Spec.Config.LauncherKubernetesProfiles["*"].ResourceProfiles)

	// the error is surfaced on the Site
	require.NoError(t, cli.Get(context.TODO(), key, fetched))
	for _, condType := range []string{"Ready", "Progressing"} {
		cond := meta.FindStatusCondition(fetched.Status.Conditions, condType)
		require.NotNil(t, cond, condType)
		assert.Equal(t, metav1.ConditionFalse, cond.Status, condType)
		assert.Equal(t, status.ReasonReconcileError, cond.Reason, condType)
		assert.Contains(t, cond.Message, `unknown resource profile "does-not-exist"`, condType)
	}
}

// TestSiteResourceProfileAccessCRDValidation checks the CRD schema (including the CEL uniqueness rule) against a
// real API server.
func TestSiteResourceProfileAccessCRDValidation(t *testing.T) {
	r := require.New(t)
	localTestEnv := localtest.LocalTestEnv{}
	cli, _, _, err := localTestEnv.Start(loadSchemes)
	t.Cleanup(func() {
		r.NoError(localTestEnv.Stop())
	})
	r.NoError(err)

	newSite := func(name string, access []v1beta1.WorkbenchResourceProfileAccess) *v1beta1.Site {
		site := defaultSite(name)
		site.UID = ""
		site.Spec.Workbench.ExperimentalFeatures = &v1beta1.InternalWorkbenchExperimentalFeatures{
			ResourceProfileAccess: access,
		}
		return site
	}

	valid := newSite("rpa-crd-valid", []v1beta1.WorkbenchResourceProfileAccess{
		{Match: "*", ResourceProfiles: []string{"default"}},
		{Match: "@power-users", ResourceProfiles: []string{"default", "medium", "zz-large"}},
		{Match: "@domain-users@example.com", ResourceProfiles: []string{"medium"}},
		{Match: "jdoe", ResourceProfiles: []string{"zz-large", "default"}},
	})
	r.NoError(cli.Create(context.TODO(), valid))

	fetched := &v1beta1.Site{}
	r.NoError(cli.Get(context.TODO(), client.ObjectKeyFromObject(valid), fetched))
	r.Equal(valid.Spec.Workbench.ExperimentalFeatures.ResourceProfileAccess, fetched.Spec.Workbench.ExperimentalFeatures.ResourceProfileAccess)

	err = cli.Create(context.TODO(), newSite("rpa-crd-duplicate", []v1beta1.WorkbenchResourceProfileAccess{
		{Match: "@power-users", ResourceProfiles: []string{"default"}},
		{Match: "@power-users", ResourceProfiles: []string{"medium"}},
	}))
	r.ErrorContains(err, "match values must be unique")

	for i, match := range []string{"@my group", "@", "@@admins", "a]b", "*admins", "**"} {
		err = cli.Create(context.TODO(), newSite(fmt.Sprintf("rpa-crd-bad-match-%d", i), []v1beta1.WorkbenchResourceProfileAccess{
			{Match: match, ResourceProfiles: []string{"default"}},
		}))
		r.ErrorContains(err, "should match", "match %q should be rejected", match)
	}

	err = cli.Create(context.TODO(), newSite("rpa-crd-duplicate-profile", []v1beta1.WorkbenchResourceProfileAccess{
		{Match: "@power-users", ResourceProfiles: []string{"default", "default"}},
	}))
	r.ErrorContains(err, "Duplicate value")

	// every referenced profile must exist: in the Site's resourceProfiles, or in the defaults when those are unset
	const unknownProfileMsg = "resourceProfileAccess references a profile not defined in resourceProfiles (or the defaults when unset)"
	customProfiles := map[string]*v1beta1.WorkbenchLauncherKubernetesResourcesConfigSection{
		"default": {Name: "Small", Cpus: "1", MemMb: "2048"},
		"large":   {Name: "Large", Cpus: "4", MemMb: "16384"},
	}

	custom := newSite("rpa-crd-custom-valid", []v1beta1.WorkbenchResourceProfileAccess{
		{Match: "*", ResourceProfiles: []string{"default"}},
		{Match: "@power-users", ResourceProfiles: []string{"default", "large"}},
	})
	custom.Spec.Workbench.ExperimentalFeatures.ResourceProfiles = customProfiles
	r.NoError(cli.Create(context.TODO(), custom))

	unknownCustom := newSite("rpa-crd-custom-unknown", []v1beta1.WorkbenchResourceProfileAccess{
		{Match: "*", ResourceProfiles: []string{"default"}},
		{Match: "@power-users", ResourceProfiles: []string{"default", "xl"}},
	})
	unknownCustom.Spec.Workbench.ExperimentalFeatures.ResourceProfiles = customProfiles
	r.ErrorContains(cli.Create(context.TODO(), unknownCustom), unknownProfileMsg)

	// "medium" is a default profile, but not one of the Site's own profiles
	notInCustom := newSite("rpa-crd-custom-default-name", []v1beta1.WorkbenchResourceProfileAccess{
		{Match: "*", ResourceProfiles: []string{"medium"}},
	})
	notInCustom.Spec.Workbench.ExperimentalFeatures.ResourceProfiles = customProfiles
	r.ErrorContains(cli.Create(context.TODO(), notInCustom), unknownProfileMsg)

	// "large" is not a default profile
	r.ErrorContains(cli.Create(context.TODO(), newSite("rpa-crd-default-unknown", []v1beta1.WorkbenchResourceProfileAccess{
		{Match: "*", ResourceProfiles: []string{"large"}},
	})), unknownProfileMsg)

	err = cli.Create(context.TODO(), newSite("rpa-crd-empty", []v1beta1.WorkbenchResourceProfileAccess{
		{Match: "", ResourceProfiles: []string{}},
	}))
	r.Error(err)
	r.ErrorContains(err, "match")
	r.ErrorContains(err, "resourceProfiles")
}

// archSpread returns a user-facing spread constraint with a nil labelSelector, as a Site would set it.
func archSpread() corev1.TopologySpreadConstraint {
	return corev1.TopologySpreadConstraint{
		MaxSkew:           1,
		TopologyKey:       "kubernetes.io/arch",
		WhenUnsatisfiable: corev1.DoNotSchedule,
		MinDomains:        ptr.To(int32(2)),
	}
}

// assertFilledSpread asserts tscs is exactly archSpread() with the operator-filled selector for
// the given instance and site, plus the expected matchLabelKeys.
func assertFilledSpread(t *testing.T, tscs []corev1.TopologySpreadConstraint, instance, site string, matchLabelKeys []string) {
	t.Helper()
	require.Len(t, tscs, 1)
	assert.Equal(t, int32(1), tscs[0].MaxSkew)
	assert.Equal(t, "kubernetes.io/arch", tscs[0].TopologyKey)
	assert.Equal(t, corev1.DoNotSchedule, tscs[0].WhenUnsatisfiable)
	require.NotNil(t, tscs[0].MinDomains)
	assert.Equal(t, int32(2), *tscs[0].MinDomains)
	assert.Equal(t, matchLabelKeys, tscs[0].MatchLabelKeys)
	require.NotNil(t, tscs[0].LabelSelector)
	assert.Equal(t, []metav1.LabelSelectorRequirement{
		{Key: "app.kubernetes.io/instance", Operator: metav1.LabelSelectorOpIn, Values: []string{instance}},
		{Key: "posit.team/site", Operator: metav1.LabelSelectorOpIn, Values: []string{site}},
	}, tscs[0].LabelSelector.MatchExpressions)
}

func TestSiteReconciler_TopologySpreadConstraintsPropagate(t *testing.T) {
	siteName := "tsc-site"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	want := []corev1.TopologySpreadConstraint{archSpread()}
	site.Spec.Connect.TopologySpreadConstraints = want
	site.Spec.Workbench.TopologySpreadConstraints = want
	site.Spec.PackageManager.TopologySpreadConstraints = want
	site.Spec.Chronicle.TopologySpreadConstraints = want
	site.Spec.Flightdeck.TopologySpreadConstraints = want

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	require.NoError(t, err)

	assert.Equal(t, want, getConnect(t, cli, siteNamespace, siteName).Spec.TopologySpreadConstraints)
	assert.Equal(t, want, getWorkbench(t, cli, siteNamespace, siteName).Spec.TopologySpreadConstraints)
	assert.Equal(t, want, getPackageManager(t, cli, siteNamespace, siteName).Spec.TopologySpreadConstraints)
	assert.Equal(t, want, getFlightdeck(t, cli, siteNamespace, siteName).Spec.TopologySpreadConstraints)
	chronicle := &v1beta1.Chronicle{}
	require.NoError(t, cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, chronicle))
	assert.Equal(t, want, chronicle.Spec.TopologySpreadConstraints)

	// Workbench session pods must not be configured with the constraint
	wb := getWorkbench(t, cli, siteNamespace, siteName)
	sessionJSON, err := json.Marshal(wb.Spec.SessionConfig)
	require.NoError(t, err)
	assert.NotContains(t, string(sessionJSON), "opologySpread")
	assert.NotContains(t, string(sessionJSON), "kubernetes.io/arch")
}

func TestSiteReconciler_TopologySpreadConstraintsDefaultNil(t *testing.T) {
	siteName := "tsc-default-site"
	siteNamespace := "posit-team"

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, defaultSite(siteName))
	require.NoError(t, err)

	assert.Nil(t, getConnect(t, cli, siteNamespace, siteName).Spec.TopologySpreadConstraints)
	assert.Nil(t, getWorkbench(t, cli, siteNamespace, siteName).Spec.TopologySpreadConstraints)
	assert.Nil(t, getPackageManager(t, cli, siteNamespace, siteName).Spec.TopologySpreadConstraints)
	assert.Nil(t, getFlightdeck(t, cli, siteNamespace, siteName).Spec.TopologySpreadConstraints)
	chronicle := &v1beta1.Chronicle{}
	require.NoError(t, cli.Get(context.TODO(), client.ObjectKey{Name: siteName, Namespace: siteNamespace}, chronicle))
	assert.Nil(t, chronicle.Spec.TopologySpreadConstraints)
}

func TestSiteReconciler_ProbesPropagate(t *testing.T) {
	siteName := "probes-propagate"
	siteNamespace := "posit-team"
	site := defaultSite(siteName)
	probes := func(period int32) *v1beta1.ProbesSpec {
		return &v1beta1.ProbesSpec{
			Startup:  &corev1.Probe{PeriodSeconds: period, FailureThreshold: 60},
			Liveness: &corev1.Probe{FailureThreshold: 4},
		}
	}
	site.Spec.Workbench.Probes = probes(11)
	site.Spec.Connect.Probes = probes(12)
	site.Spec.PackageManager.Probes = probes(13)

	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, site)
	require.NoError(t, err)

	wb := getWorkbench(t, cli, siteNamespace, siteName)
	require.NotNil(t, wb.Spec.Probes)
	assert.Equal(t, int32(11), wb.Spec.Probes.Startup.PeriodSeconds)
	assert.Equal(t, int32(4), wb.Spec.Probes.Liveness.FailureThreshold)

	c := getConnect(t, cli, siteNamespace, siteName)
	require.NotNil(t, c.Spec.Probes)
	assert.Equal(t, int32(12), c.Spec.Probes.Startup.PeriodSeconds)

	pm := &v1beta1.PackageManager{}
	require.NoError(t, cli.Get(context.Background(), client.ObjectKey{Namespace: siteNamespace, Name: siteName}, pm))
	require.NotNil(t, pm.Spec.Probes)
	assert.Equal(t, int32(13), pm.Spec.Probes.Startup.PeriodSeconds)
}

func TestSiteReconciler_NoProbesByDefault(t *testing.T) {
	siteName := "probes-none"
	siteNamespace := "posit-team"
	cli, _, err := runFakeSiteReconciler(t, siteNamespace, siteName, defaultSite(siteName))
	require.NoError(t, err)
	assert.Nil(t, getWorkbench(t, cli, siteNamespace, siteName).Spec.Probes)
	assert.Nil(t, getConnect(t, cli, siteNamespace, siteName).Spec.Probes)
}
