package core

import (
	"cmp"
	"context"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/go-logr/logr"
	"github.com/posit-dev/team-operator/api/core/v1beta1"
	"github.com/posit-dev/team-operator/api/product"
	"github.com/posit-dev/team-operator/internal"
	"github.com/posit-dev/team-operator/internal/status"
	v12 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
	controllerruntime "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func (r *SiteReconciler) reconcileWorkbench(
	ctx context.Context,
	req controllerruntime.Request,
	site *v1beta1.Site,
	dbHost string,
	sslMode string,
	volumeName string,
	storageClassName string,
	additionalVolumes []product.VolumeSpec,
	packageManagerRepoUrl string,
	workbenchUrl string,
) error {

	l := r.GetLogger(ctx).WithValues(
		"event", "reconcile-workbench",
	)

	workbenchServerImage := site.Spec.Workbench.Image

	defaultSessionImage := site.Spec.Workbench.DefaultSessionImage
	if defaultSessionImage == "" {
		defaultSessionImage = workbenchServerImage
	}

	workbenchLogLevel := v1beta1.WorkbenchLogLevelInfo
	if site.Spec.Debug {
		workbenchLogLevel = v1beta1.WorkbenchLogLevelDebug
	}

	workbenchLogFormat := v1beta1.WorkbenchLogFormatPretty
	if site.Spec.LogFormat == product.LogFormatJson {
		workbenchLogFormat = v1beta1.WorkbenchLogFormatJson
	}

	adminGroup := "workbench-admin"
	if len(site.Spec.Workbench.AdminGroups) > 0 {
		adminGroup = strings.Join(site.Spec.Workbench.AdminGroups, ",")
	}

	adminSuperuserGroup := ""
	if len(site.Spec.Workbench.AdminSuperuserGroups) > 0 {
		adminSuperuserGroup = strings.Join(site.Spec.Workbench.AdminSuperuserGroups, ",")
	}

	lbEnabled := checkBool(site.Spec.Workbench.LoadBalancingEnabled, true)
	lbEnabledInt := 0
	sharedStoragePath := ""
	if lbEnabled {
		lbEnabledInt = 1
		sharedStoragePath = sharedStorageMountPath
	}

	connectEnabled := checkBool(site.Spec.Connect.Enabled, true)
	connectServerUrl := "https://" + connectDomain(site)

	positPackageManagerUrl, reposConfig := workbenchPackageRepos(site, packageManagerRepoUrl)
	rserverExtra := site.Spec.Workbench.AdditionalConfigs
	sessionImage := product.StripImageLabel(defaultSessionImage)

	threadPoolSize := 16
	// The Workbench team suggested launcher-sessions-proxy-timeout-seconds=2 is a better
	// default for Kubernetes environments. Set as the managed default; a Site can still
	// override it via Workbench.ExperimentalFeatures.LauncherSessionsProxyTimeoutSeconds.
	proxyMaxWaitSecs := 2
	vsCodeArgs := "--host=0.0.0.0"
	resourceProfiles := defaultWorkbenchResourceProfiles()
	var resourceProfileAccess []v1beta1.WorkbenchResourceProfileAccess
	if site.Spec.Workbench.ExperimentalFeatures != nil {
		if site.Spec.Workbench.ExperimentalFeatures.WwwThreadPoolSize != nil {
			threadPoolSize = *site.Spec.Workbench.ExperimentalFeatures.WwwThreadPoolSize
		}

		if site.Spec.Workbench.ExperimentalFeatures.LauncherSessionsProxyTimeoutSeconds != nil {
			proxyMaxWaitSecs = *site.Spec.Workbench.ExperimentalFeatures.LauncherSessionsProxyTimeoutSeconds
		}

		if site.Spec.Workbench.ExperimentalFeatures.VsCodeExtensionsDir != "" {
			vsCodeArgs += " --extensions-dir=" + site.Spec.Workbench.ExperimentalFeatures.VsCodeExtensionsDir
		}

		if len(site.Spec.Workbench.ExperimentalFeatures.ResourceProfiles) > 0 {
			resourceProfiles = site.Spec.Workbench.ExperimentalFeatures.ResourceProfiles
		}

		resourceProfileAccess = site.Spec.Workbench.ExperimentalFeatures.ResourceProfileAccess
	}

	// The Site CRD rejects invalid lists at apply time, so this is defense in depth. An invalid list must not reach
	// the Workbench CR, so the last applied Workbench configuration is kept.
	if err := validateResourceProfileAccess(resourceProfileAccess, resourceProfiles); err != nil {
		return err
	}

	launcherProfiles, launcherProfilesOrder := buildLauncherKubernetesProfiles(
		l,
		v1beta1.WorkbenchLauncherKubernetesProfilesConfigSection{
			// TODO: allow configuring...
			// container-images entries may carry a "::Label" display suffix, but
			// default-container-image must be the bare image reference.
			ContainerImages:       product.ConcatLists([]string{defaultSessionImage}, site.Spec.Workbench.ExtraSessionImages),
			DefaultContainerImage: product.StripImageLabel(defaultSessionImage),
			AllowUnknownImages:    1,
			MemoryRequestRatio:    getMemoryRequestRatio(site.Spec.Workbench.ExperimentalFeatures),
			CpuRequestRatio:       getCpuRequestRatio(site.Spec.Workbench.ExperimentalFeatures),
			ResourceProfiles:      getResourceProfileKeys(resourceProfiles),
		},
		resourceProfileAccess,
		resourceProfiles,
	)

	targetWorkbench := &v1beta1.Workbench{
		ObjectMeta: v1.ObjectMeta{
			Name:      req.Name,
			Namespace: req.Namespace,
			Labels: map[string]string{
				v1beta1.ManagedByLabelKey: LabelManagedByValue,
			},
			OwnerReferences: site.OwnerReferencesForChildren(),
		},
		Spec: v1beta1.WorkbenchSpec{
			AwsAccountId:         site.Spec.AwsAccountId,
			ClusterDate:          site.Spec.ClusterDate,
			WorkloadCompoundName: site.Spec.WorkloadCompoundName,
			OffHostExecution:     true,
			Snowflake:            site.Spec.Workbench.Snowflake,
			Config: v1beta1.WorkbenchConfig{
				WorkbenchIniConfig: v1beta1.WorkbenchIniConfig{
					Launcher: &v1beta1.WorkbenchLauncherConfig{
						Server: &v1beta1.WorkbenchLauncherServerConfig{
							Address:              "127.0.0.1",
							Port:                 "5559",
							ServerUser:           "rstudio-server",
							AdminGroup:           "rstudio-server",
							AuthorizationEnabled: 1,
							ThreadPoolSize:       4,
						},
						Cluster: &v1beta1.WorkbenchLauncherClusterConfig{
							Name: "Kubernetes",
							Type: "Kubernetes",
						},
					},
					VsCode: &v1beta1.WorkbenchVsCodeConfig{
						Enabled:                 1,
						Args:                    vsCodeArgs,
						SessionTimeoutKillHours: vsCodeSessionTimeoutKillHours(site.Spec.Workbench),
					},
					Logging: &v1beta1.WorkbenchLoggingConfig{
						All: &v1beta1.WorkbenchLoggingSection{
							LogLevel:         workbenchLogLevel,
							LoggerType:       v1beta1.WorkbenchLoggerTypeStdErr,
							LogMessageFormat: workbenchLogFormat,
						},
					},
					Jupyter: &v1beta1.WorkbenchJupyterConfig{
						NotebooksEnabled: 1,
						LabsEnabled:      1,
					},
					RServer: &v1beta1.WorkbenchRServerConfig{
						LoadBalancingEnabled:                   lbEnabledInt,
						ServerSharedStoragePath:                sharedStoragePath,
						ServerHealthCheckEnabled:               1,
						AuthPamSessionsEnabled:                 1,
						AdminEnabled:                           1,
						AdminGroup:                             adminGroup,
						AdminSuperuserGroup:                    adminSuperuserGroup,
						WwwPort:                                8787,
						ServerProjectSharing:                   0,
						LauncherAddress:                        "127.0.0.1",
						LauncherPort:                           5559,
						LauncherSessionsEnabled:                1,
						WwwFrameOrigin:                         fmt.Sprintf("https://%s", site.Spec.Domain),
						UserProvisioningEnabled:                1,
						UserHomedirPath:                        "/home",
						WwwThreadPoolSize:                      threadPoolSize,
						LauncherSessionsProxyTimeoutSeconds:    proxyMaxWaitSecs,
						WorkbenchApiEnabled:                    site.Spec.Workbench.ApiSettings.WorkbenchApiEnabled,
						WorkbenchApiAdminEnabled:               site.Spec.Workbench.ApiSettings.WorkbenchApiAdminEnabled,
						WorkbenchApiSuperAdminEnabled:          site.Spec.Workbench.ApiSettings.WorkbenchApiSuperAdminEnabled,
						LauncherSessionsAutoUpdate:             1,
						LauncherSessionsInitContainerImageName: site.Spec.Workbench.SessionInitContainerImageName,
						LauncherSessionsInitContainerImageTag:  site.Spec.Workbench.SessionInitContainerImageTag,
						LauncherSessionsContainerImage:         defaultUnlessSet(rserverExtra, "rserver.conf", "launcher-sessions-container-image", sessionImage),
						PositPackageManagerUrl:                 positPackageManagerUrl,
						RsessionWhichR:                         defaultUnlessSet(rserverExtra, "rserver.conf", "rsession-which-r", site.Spec.Workbench.RSessionWhich),
						LauncherPositronInitContainerEnabled:   positronInitContainerEnabled(site.Spec.Workbench.PositronSettings.Version),
						LauncherPositronInitContainerImageName: positronInitContainerImage(site.Spec.Workbench.PositronSettings.Version),
						LauncherPositronInitContainerImageTag:  positronInitContainerImageTag(site.Spec.Workbench.PositronSettings.Version),
					},

					// NOTE: this gets overwritten later when we configure off-host execution (adhoc in the workbench controller)
					LauncherKubernetes: &v1beta1.WorkbenchLauncherKubernetesConfig{},

					Resources: resourceProfiles,
				},
				WorkbenchSessionIniConfig: v1beta1.WorkbenchSessionIniConfig{
					RSession: &v1beta1.WorkbenchRSessionConfig{
						// Only set DefaultRSConnectServer if Connect is enabled
						// When Connect is disabled (Enabled=false), leave this empty so Workbench
						// doesn't have a config entry pointing to a non-existent service
						DefaultRSConnectServer: func() string {
							if site.Spec.Connect.Enabled != nil && *site.Spec.Connect.Enabled == false {
								return ""
							}
							return connectServerUrl
						}(),
						CopilotEnabled:          1,
						SessionTimeoutKillHours: rstudioSessionTimeoutKillHours(site.Spec.Workbench),
					},
					Repos: reposConfig,
					Positron: &v1beta1.WorkbenchPositronConfig{
						Enabled: site.Spec.Workbench.PositronSettings.Enabled,
						Exe: derivePositronExe(
							site.Spec.Workbench.PositronSettings.Exe,
							site.Spec.Workbench.PositronSettings.Version,
						),
						Args:                         site.Spec.Workbench.PositronSettings.Args,
						DefaultSessionContainerImage: site.Spec.Workbench.PositronSettings.DefaultSessionContainerImage,
						SessionContainerImages:       site.Spec.Workbench.PositronSettings.SessionContainerImages,
						PositronSessionPath:          site.Spec.Workbench.PositronSettings.PositronSessionPath,
						SessionNoProfile:             site.Spec.Workbench.PositronSettings.SessionNoProfile,
						UserDataDir:                  site.Spec.Workbench.PositronSettings.UserDataDir,
						AllowFileDownloads:           site.Spec.Workbench.PositronSettings.AllowFileDownloads,
						AllowFileUploads:             site.Spec.Workbench.PositronSettings.AllowFileUploads,
						SessionTimeoutKillHours:      positronSessionTimeoutKillHours(site.Spec.Workbench),
					},
				},
				WorkbenchSessionNewlineConfig: v1beta1.WorkbenchSessionNewlineConfig{
					VsCodeExtensionsConf:   site.Spec.Workbench.VsCodeExtensions,
					PositronExtensionsConf: site.Spec.Workbench.PositronSettings.Extensions,
				},
				WorkbenchSessionJsonConfig: v1beta1.WorkbenchSessionJsonConfig{
					VSCodeUserSettingsJson:   site.Spec.Workbench.VsCodeUserSettings,
					PositronUserSettingsJson: site.Spec.Workbench.PositronSettings.UserSettings,
				},
				WorkbenchProfilesConfig: v1beta1.WorkbenchProfilesConfig{
					LauncherKubernetesProfiles:      launcherProfiles,
					LauncherKubernetesProfilesOrder: launcherProfilesOrder,
				},
			},
			SecretConfig: v1beta1.WorkbenchSecretConfig{
				WorkbenchSecretIniConfig: v1beta1.WorkbenchSecretIniConfig{
					Databricks: map[string]*v1beta1.WorkbenchDatabricksConfig{},
				},
			},
			SessionConfig: &product.SessionConfig{
				Pod: &product.PodConfig{
					NodeSelector:       site.Spec.Workbench.NodeSelector,
					Tolerations:        site.Spec.Workbench.SessionTolerations,
					ImagePullPolicy:    site.Spec.Workbench.ImagePullPolicy,
					ImagePullSecrets:   product.MakePullSecrets(site.Spec.ImagePullSecrets),
					ServiceAccountName: fmt.Sprintf("%s-workbench-session", req.Name),
				},
			},
			License:    site.Spec.Workbench.License,
			Volume:     site.Spec.Workbench.Volume,
			SecretType: site.Spec.Secret.Type,
			Url:        workbenchUrl,
			ParentUrl:  site.Spec.Domain,
			DatabaseConfig: v1beta1.PostgresDatabaseConfig{
				Host:           dbHost,
				DropOnTeardown: site.Spec.DropDatabaseOnTeardown,
				SslMode:        sslMode,
			},
			MainDatabaseCredentialSecret: site.Spec.MainDatabaseCredentialSecret,
			IngressClass:                 site.Spec.IngressClass,
			IngressAnnotations:           site.Spec.IngressAnnotations,
			Image:                        workbenchServerImage,
			ImagePullPolicy:              site.Spec.Workbench.ImagePullPolicy,
			ChronicleAgentImage:          site.Spec.Chronicle.AgentImage,
			AdditionalVolumes:            additionalVolumes,
			ImagePullSecrets:             site.Spec.ImagePullSecrets,
			NodeSelector:                 site.Spec.Workbench.NodeSelector,
			TopologySpreadConstraints:    site.Spec.Workbench.TopologySpreadConstraints,
			Resources:                    site.Spec.Workbench.Resources,
			Tolerations:                  site.Spec.Workbench.Tolerations,
			AddEnv:                       site.Spec.Workbench.AddEnv,
			EnvVars:                      site.Spec.Workbench.EnvVars,
			Auth:                         site.Spec.Workbench.Auth,
			Secret:                       site.Spec.Secret,
			WorkloadSecret:               site.Spec.WorkloadSecret,
			Replicas:                     product.PassDefaultReplicas(site.Spec.Workbench.Replicas, 1),
		},
	}
	// potentially enable experimental features
	if site.Spec.Workbench.ExperimentalFeatures != nil {
		// TODO: we could really benefit from a "nil-safe" way to set a value in a struct... filling in defaults along the way
		if site.Spec.Workbench.ExperimentalFeatures.EnableManagedCredentialJobs {
			targetWorkbench.Spec.Config.RSession.ManagedCredentialsInJobsEnabled = 1
		}

		// the default behavior in workbench is "ask," but we relax that to "no" as it can be costly in disk and time
		if site.Spec.Workbench.ExperimentalFeatures.SessionSaveActionDefault == v1beta1.SessionSaveActionEmpty {
			targetWorkbench.Spec.Config.RSession.SessionSaveActionDefault = v1beta1.SessionSaveActionNone
		} else {
			targetWorkbench.Spec.Config.RSession.SessionSaveActionDefault = site.Spec.Workbench.ExperimentalFeatures.SessionSaveActionDefault
		}

		if site.Spec.Workbench.ExperimentalFeatures.NonRoot {
			targetWorkbench.Spec.NonRoot = true
		}
		if site.Spec.Workbench.ExperimentalFeatures.FirstProjectTemplatePath != "" {
			if targetWorkbench.Spec.Config.RSession != nil {
				targetWorkbench.Spec.Config.RSession.SessionFirstProjectTemplatePath = site.Spec.Workbench.ExperimentalFeatures.FirstProjectTemplatePath
			} else {
				targetWorkbench.Spec.Config.RSession = &v1beta1.WorkbenchRSessionConfig{
					SessionFirstProjectTemplatePath: site.Spec.Workbench.ExperimentalFeatures.FirstProjectTemplatePath,
				}
			}
		}
		if site.Spec.Workbench.ExperimentalFeatures.SessionServiceAccountName != "" {
			saName := site.Spec.Workbench.ExperimentalFeatures.SessionServiceAccountName
			if targetWorkbench.Spec.SessionConfig == nil {
				targetWorkbench.Spec.SessionConfig = &product.SessionConfig{
					Pod: &product.PodConfig{
						ServiceAccountName: saName,
					},
				}
			} else if targetWorkbench.Spec.SessionConfig.Pod == nil {
				targetWorkbench.Spec.SessionConfig.Pod = &product.PodConfig{
					ServiceAccountName: saName,
				}
			} else {
				targetWorkbench.Spec.SessionConfig.Pod.ServiceAccountName = saName
			}
		}
		if site.Spec.Workbench.ExperimentalFeatures.PrivilegedSessions {
			if targetWorkbench.Spec.SessionConfig != nil {
				if targetWorkbench.Spec.SessionConfig.Pod != nil {
					targetWorkbench.Spec.SessionConfig.Pod.ContainerSecurityContext = v12.SecurityContext{
						Privileged: ptr.To(true),
					}
				} else {
					targetWorkbench.Spec.SessionConfig.Pod = &product.PodConfig{
						ContainerSecurityContext: v12.SecurityContext{
							Privileged: ptr.To(true),
						},
					}
				}
			} else {
				targetWorkbench.Spec.SessionConfig = &product.SessionConfig{
					Pod: &product.PodConfig{
						ContainerSecurityContext: v12.SecurityContext{
							Privileged: ptr.To(true),
						},
					},
				}
			}

		}

		if site.Spec.Workbench.ExperimentalFeatures.VsCodePath != "" {
			if targetWorkbench.Spec.Config.WorkbenchIniConfig.VsCode == nil {
				targetWorkbench.Spec.Config.WorkbenchIniConfig.VsCode = &v1beta1.WorkbenchVsCodeConfig{}
			}
			targetWorkbench.Spec.Config.WorkbenchIniConfig.VsCode.Exe = site.Spec.Workbench.ExperimentalFeatures.VsCodePath
		}

		targetWorkbench.Spec.DsnSecret = site.Spec.Workbench.ExperimentalFeatures.DsnSecret

		// set session env vars and image pull policy
		if targetWorkbench.Spec.SessionConfig != nil {
			if targetWorkbench.Spec.SessionConfig.Pod != nil {
				targetWorkbench.Spec.SessionConfig.Pod.Env = site.Spec.Workbench.ExperimentalFeatures.SessionEnvVars
				targetWorkbench.Spec.SessionConfig.Pod.ImagePullPolicy = site.Spec.Workbench.ExperimentalFeatures.SessionImagePullPolicy
			} else {
				targetWorkbench.Spec.SessionConfig.Pod = &product.PodConfig{
					Env:             site.Spec.Workbench.ExperimentalFeatures.SessionEnvVars,
					ImagePullPolicy: site.Spec.Workbench.ExperimentalFeatures.SessionImagePullPolicy,
				}
			}
		} else {
			targetWorkbench.Spec.SessionConfig = &product.SessionConfig{
				Pod: &product.PodConfig{
					Env:             site.Spec.Workbench.ExperimentalFeatures.SessionEnvVars,
					ImagePullPolicy: site.Spec.Workbench.ExperimentalFeatures.SessionImagePullPolicy,
				},
			}
		}

		if site.Spec.Workbench.ExperimentalFeatures.LauncherEnvPath != "" {
			targetWorkbench.Spec.Config.WorkbenchDcfConfig = v1beta1.WorkbenchDcfConfig{
				LauncherEnv: &v1beta1.WorkbenchLauncherEnvConfig{
					JobType: "session",
					Environment: map[string]string{
						"PATH": site.Spec.Workbench.ExperimentalFeatures.LauncherEnvPath,
					},
				},
			}
		}

		if site.Spec.Workbench.ExperimentalFeatures.ChronicleSidecarProductApiKeyEnabled {
			targetWorkbench.Spec.ChronicleSidecarProductApiKeyEnabled = true
		}

		if site.Spec.Workbench.ExperimentalFeatures.ForceAdminUiEnabled {
			targetWorkbench.Spec.Config.RServer.ForceAdminUiEnabled = 1
		}

		if site.Spec.Workbench.ExperimentalFeatures.AuditDatabaseEnabled {
			targetWorkbench.Spec.AuditDatabaseEnabled = true
		}

		if site.Spec.Workbench.ExperimentalFeatures.ReadinessProbePath != nil {
			targetWorkbench.Spec.ReadinessProbePath = site.Spec.Workbench.ExperimentalFeatures.ReadinessProbePath
		}
	}

	if connectEnabled {
		targetWorkbench.Spec.SessionConfig.Pod.Env = withDefaultEnvVar(
			targetWorkbench.Spec.SessionConfig.Pod.Env, "CONNECT_SERVER", connectServerUrl,
		)
	}

	// set user provisioning
	if site.Spec.Workbench.CreateUsersAutomatically {
		targetWorkbench.Spec.Config.RServer.UserProvisioningRegisterOnFirstLogin = 1
	}

	// set databricks config if it exists
	databricksEnabled := false
	for k, v := range site.Spec.Workbench.Databricks {
		databricksEnabled = true
		targetWorkbench.Spec.SecretConfig.Databricks[k] = &v1beta1.WorkbenchDatabricksConfig{
			Name:     v.Name,
			Url:      v.Url,
			ClientId: v.ClientId,
		}
	}
	if site.Spec.Workbench.ExperimentalFeatures != nil && site.Spec.Workbench.ExperimentalFeatures.DatabricksForceEnabled {
		databricksEnabled = true
	}
	if databricksEnabled {
		if targetWorkbench.Spec.Config.WorkbenchIniConfig.RServer == nil {
			targetWorkbench.Spec.Config.WorkbenchIniConfig.RServer = &v1beta1.WorkbenchRServerConfig{}
		}
		targetWorkbench.Spec.Config.WorkbenchIniConfig.RServer.DatabricksEnabled = 1
	}

	// Apply Site-level Jupyter configuration if provided
	if site.Spec.Workbench.JupyterConfig != nil {
		targetWorkbench.Spec.Config.WorkbenchIniConfig.Jupyter = site.Spec.Workbench.JupyterConfig
	}

	// Propagate additional configs for server config files
	if site.Spec.Workbench.AdditionalConfigs != nil {
		targetWorkbench.Spec.Config.WorkbenchIniConfig.AdditionalConfigs = site.Spec.Workbench.AdditionalConfigs
	}

	// Propagate additional configs for session config files
	if site.Spec.Workbench.AdditionalSessionConfigs != nil {
		targetWorkbench.Spec.Config.WorkbenchSessionIniConfig.AdditionalConfigs = site.Spec.Workbench.AdditionalSessionConfigs
	}

	// Propagate audited jobs configuration
	if site.Spec.Workbench.AuditedJobs != nil {
		aj := site.Spec.Workbench.AuditedJobs
		if aj.Enabled != nil {
			targetWorkbench.Spec.Config.RServer.AuditedJobs = aj.Enabled
		}
		// When nothing backs the path, Workbench keeps its default one. The Site condition reports it.
		if aj.StoragePath != "" && !auditStorageUnmounted(site, additionalVolumes) {
			targetWorkbench.Spec.Config.RServer.AuditedJobsStoragePath = aj.StoragePath
		}
		if aj.PrivateKeyPath != "" {
			targetWorkbench.Spec.Config.RServer.AuditedJobsPrivateKeyPath = aj.PrivateKeyPath
		}
		if aj.PublicKeyPaths != "" {
			targetWorkbench.Spec.Config.RServer.AuditedJobsPublicKeyPaths = aj.PublicKeyPaths
		}
		if aj.LogLimit != nil {
			targetWorkbench.Spec.Config.RServer.AuditedJobsLogLimit = aj.LogLimit
		}
		if aj.DeletionExpiry != nil {
			targetWorkbench.Spec.Config.RServer.AuditedJobsDeletionExpiry = aj.DeletionExpiry
		}
		if aj.VanillaRequired != nil {
			targetWorkbench.Spec.Config.RServer.AuditedJobsVanillaRequired = aj.VanillaRequired
		}
		if aj.DetailsEnvironment != nil {
			targetWorkbench.Spec.Config.RServer.AuditedJobsDetailsEnvironment = aj.DetailsEnvironment
		}
		if aj.DetailsUserDefined != nil {
			targetWorkbench.Spec.Config.RServer.AuditedJobsDetailsUserDefined = aj.DetailsUserDefined
		}
	}

	// if landing/auth page is customized
	if site.Spec.Workbench.AuthLoginPageHtml != "" {
		targetWorkbench.Spec.AuthLoginPageHtml = site.Spec.Workbench.AuthLoginPageHtml
	}

	// Propagate SCIM config
	targetWorkbench.Spec.SCIM = site.Spec.Workbench.SCIM

	// Propagate session label controller config (nil = feature disabled for this site)
	targetWorkbench.Spec.Probes = site.Spec.Workbench.Probes.DeepCopy()
	targetWorkbench.Spec.SessionLabels = site.Spec.Workbench.SessionLabels

	// if volumeSource.type is set, then force volume creation for Workbench
	if site.Spec.VolumeSource.Type != v1beta1.VolumeSourceTypeNone {
		if targetWorkbench.Spec.Volume == nil {
			targetWorkbench.Spec.Volume = &product.VolumeSpec{}
		}
		targetWorkbench.Spec.Volume.Create = true
		targetWorkbench.Spec.Volume.AccessModes = []string{"ReadWriteMany"}
		targetWorkbench.Spec.Volume.VolumeName = volumeName
		if site.Spec.VolumeSource.Type == v1beta1.VolumeSourceTypeAzureNetApp {
			targetWorkbench.Spec.Volume.Size = "50Gi" // netapp operator has 50Gi minimum for pvc
		}
		targetWorkbench.Spec.Volume.StorageClassName = storageClassName
	}

	workbench := &v1beta1.Workbench{
		ObjectMeta: v1.ObjectMeta{
			Name:      req.Name,
			Namespace: req.Namespace,
		},
	}

	if _, err := internal.CreateOrUpdateResource(ctx, r.Client, r.Scheme, l, workbench, site, func() error {
		workbench.Labels = targetWorkbench.Labels
		// Suspended is intentionally absent from targetWorkbench.Spec: CreateOrUpdate
		// does a full spec replacement (regular Update, not SSA), so any prior
		// Suspended=true is cleared when Workbench is re-enabled.
		workbench.Spec = targetWorkbench.Spec
		return nil
	}); err != nil {
		l.Error(err, "error creating workbench instance")
		return err
	}

	return nil
}

// withDefaultEnvVar returns env with name=value appended, unless env already sets name. env is not modified.
func withDefaultEnvVar(env []v12.EnvVar, name, value string) []v12.EnvVar {
	for _, e := range env {
		if e.Name == name {
			return env
		}
	}
	out := make([]v12.EnvVar, 0, len(env)+1)
	out = append(out, env...)
	return append(out, v12.EnvVar{Name: name, Value: value})
}

// vsCodeSessionTimeoutKillHours returns the per-IDE value if set (0 means off), then the Workbench-wide value. With
// neither, it is 1 when the Site has a vsCodeConfig, and 0 (off) when it does not.
func vsCodeSessionTimeoutKillHours(w v1beta1.InternalWorkbenchSpec) int {
	fallback := 0
	if w.VSCodeSettings != (v1beta1.VSCodeConfig{}) {
		fallback = 1
	}
	return ptr.Deref(cmp.Or(w.VSCodeSettings.SessionTimeoutKillHours, w.SessionTimeoutKillHours), fallback)
}

// positronSessionTimeoutKillHours returns the per-IDE value if set (0 means off), then the Workbench-wide value.
func positronSessionTimeoutKillHours(w v1beta1.InternalWorkbenchSpec) int {
	return ptr.Deref(cmp.Or(w.PositronSettings.SessionTimeoutKillHours, w.SessionTimeoutKillHours), 0)
}

// rstudioSessionTimeoutKillHours returns "", so the key is left out of rsession.conf, when there is no
// Workbench-wide value or when additionalSessionConfigs already sets the key (the RStudio per-IDE value).
func rstudioSessionTimeoutKillHours(w v1beta1.InternalWorkbenchSpec) string {
	if w.SessionTimeoutKillHours == nil || additionalConfigSetsKey(w.AdditionalSessionConfigs, "rsession.conf", "session-timeout-kill-hours") {
		return ""
	}
	return strconv.Itoa(*w.SessionTimeoutKillHours)
}

// additionalConfigSetsKey reports whether the user-provided content for file in configs already sets key.
// Blank lines and comment lines (starting with # or ;) are ignored.
func additionalConfigSetsKey(configs map[string]string, file, key string) bool {
	for _, line := range strings.Split(configs[file], "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if k, _, found := strings.Cut(line, "="); found && strings.TrimSpace(k) == key {
			return true
		}
	}
	return false
}

// defaultUnlessSet returns value, or the zero value when the user already sets key in file via additional configs.
func defaultUnlessSet[T any](configs map[string]string, file, key string, value T) T {
	if additionalConfigSetsKey(configs, file, key) {
		var zero T
		return zero
	}
	return value
}

// workbenchPackageRepos returns the default R repository settings for Workbench: posit-package-manager-url for
// rserver.conf, or a CRAN entry for repos.conf. Workbench does not support using both, so at most one is returned.
// A repository setting that the Site already has is never overridden:
//   - A CRAN entry in repos.conf, posit-package-manager-url, r-cran-repos or r-cran-repos-file in the additional
//     configs: the operator adds nothing, even when packageManagerUrl is set.
//   - packageManagerUrl is a full repository URL, so it goes to repos.conf.
//   - repos.conf content without its own CRAN entry still gets the default CRAN entry.
func workbenchPackageRepos(site *v1beta1.Site, packageManagerRepoUrl string) (string, *v1beta1.WorkbenchRepoConfig) {
	w := site.Spec.Workbench
	if additionalConfigSetsKey(w.AdditionalSessionConfigs, "repos.conf", "CRAN") {
		return "", nil
	}
	if additionalConfigSetsKey(w.AdditionalConfigs, "rserver.conf", "posit-package-manager-url") ||
		additionalConfigSetsKey(w.AdditionalSessionConfigs, "rsession.conf", "r-cran-repos") ||
		additionalConfigSetsKey(w.AdditionalSessionConfigs, "rsession.conf", "r-cran-repos-file") {
		return "", nil
	}
	cran := &v1beta1.WorkbenchRepoConfig{CRAN: packageManagerRepoUrl}
	if site.Spec.PackageManagerUrl != "" {
		return "", cran
	}
	if !checkBool(site.Spec.PackageManager.Enabled, true) {
		return "", nil
	}
	if strings.TrimSpace(w.AdditionalSessionConfigs["repos.conf"]) != "" {
		return "", cran
	}
	return "https://" + packageManagerDomain(site), nil
}

// defaultWorkbenchResourceProfiles are used when the Site sets no resourceProfiles. The CEL rule on
// InternalWorkbenchExperimentalFeatures hard-codes these keys; TestDefaultWorkbenchResourceProfilesMatchCEL keeps
// them in sync.
func defaultWorkbenchResourceProfiles() map[string]*v1beta1.WorkbenchLauncherKubernetesResourcesConfigSection {
	return map[string]*v1beta1.WorkbenchLauncherKubernetesResourcesConfigSection{
		"default": {
			Name:  "Small",
			Cpus:  "1",
			MemMb: "2000",
		},
		"medium": {
			Name:  "Medium",
			Cpus:  "2",
			MemMb: "4000",
		},
		"zz-large": {
			Name:  "Large",
			Cpus:  "4",
			MemMb: "8000",
		},
	}
}

// getResourceProfileKeys extracts the keys from a resource profiles map
func getResourceProfileKeys(resourceProfiles map[string]*v1beta1.WorkbenchLauncherKubernetesResourcesConfigSection) []string {
	keys := make([]string, 0, len(resourceProfiles))
	for key := range resourceProfiles {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

const sharedStorageMountPath = "/mnt/shared-storage"

// isPathUnder reports whether p is dir or inside it, after cleaning both.
func isPathUnder(p, dir string) bool {
	p, dir = path.Clean(p), path.Clean(dir)
	return p == dir || strings.HasPrefix(p, strings.TrimSuffix(dir, "/")+"/")
}

// writableVolumeCovers reports whether p is on a writable volume. When mounts are nested, the deepest one decides.
func writableVolumeCovers(p string, volumes []product.VolumeSpec) bool {
	deepest, writable := 0, false
	for _, v := range volumes {
		if v.MountPath == "" || !isPathUnder(p, v.MountPath) {
			continue
		}
		if n := len(path.Clean(v.MountPath)); n > deepest {
			deepest, writable = n, !v.ReadOnly
		}
	}
	return writable
}

// auditStorageUnmounted reports whether auditedJobs.storagePath is under the shared-storage mount, load balancing is
// off (so the operator does not mount it), and no writable additional volume covers the path.
func auditStorageUnmounted(site *v1beta1.Site, additionalVolumes []product.VolumeSpec) bool {
	aj := site.Spec.Workbench.AuditedJobs
	if aj == nil || aj.StoragePath == "" || checkBool(site.Spec.Workbench.LoadBalancingEnabled, true) {
		return false
	}
	return isPathUnder(aj.StoragePath, sharedStorageMountPath) && !writableVolumeCovers(aj.StoragePath, additionalVolumes)
}

// setAuditStorageCondition adds a warning condition to the Site when audited jobs are on but their configured path
// is not mounted, and removes it otherwise. It does not change the Ready condition.
func setAuditStorageCondition(l logr.Logger, site *v1beta1.Site, additionalVolumes []product.VolumeSpec) {
	aj := site.Spec.Workbench.AuditedJobs
	if !checkBool(site.Spec.Workbench.Enabled, true) || aj == nil || ptr.Deref(aj.Enabled, 0) != 1 ||
		!auditStorageUnmounted(site, additionalVolumes) {
		apimeta.RemoveStatusCondition(&site.Status.Conditions, status.TypeAuditStorageNotPersistent)
		return
	}
	msg := "workbench.auditedJobs.storagePath is under " + sharedStorageMountPath + ", which is not mounted when " +
		"loadBalancingEnabled is false. Audit records go to local pod storage and are lost when the pod is replaced. " +
		"Mount a writable volume at the path with workbench.additionalVolumes."
	l.Info("WARNING: "+msg, "storagePath", aj.StoragePath)
	apimeta.SetStatusCondition(&site.Status.Conditions, v1.Condition{
		Type:               status.TypeAuditStorageNotPersistent,
		Status:             v1.ConditionTrue,
		ObservedGeneration: site.Generation,
		Reason:             status.ReasonSharedStorageNotMounted,
		Message:            msg,
	})
}

// resourceProfileAccessMatchAll is the launcher.kubernetes.profiles.conf section that applies to every user
const resourceProfileAccessMatchAll = "*"

// Size limits on resourceProfileAccess. These mirror the MaxLength and MaxItems markers on
// WorkbenchResourceProfileAccess and InternalWorkbenchExperimentalFeatures.ResourceProfileAccess.
const (
	resourceProfileAccessMaxEntries  = 64
	resourceProfileAccessMaxMatchLen = 256
	resourceProfileAccessMaxProfiles = 64
)

// validateResourceProfileAccessMatch mirrors the Pattern marker on WorkbenchResourceProfileAccess.Match,
// ^(\*|@?[^\s\[\]@*][^\s\[\]]*)$, which the API server enforces at admission. Keep the two in sync; a parity test
// runs the same inputs through both. Brackets would break the INI section header. Rejecting whitespace is a
// conservative choice: Workbench user provisioning normalizes group names (lowercase, spaces to "_"), so provisioned
// group names never contain whitespace. Whitespace means RE2's ASCII \s ([\t\n\f\r ]), not unicode.IsSpace, so
// this check agrees with the Pattern.
func validateResourceProfileAccessMatch(match string) error {
	if match == resourceProfileAccessMatchAll {
		return nil
	}
	if match == "" {
		return fmt.Errorf("match must not be empty")
	}
	if utf8.RuneCountInString(match) > resourceProfileAccessMaxMatchLen { // MaxLength counts characters, not bytes
		return fmt.Errorf("match must be at most %d characters", resourceProfileAccessMaxMatchLen)
	}
	name := strings.TrimPrefix(match, "@")
	switch {
	case name == "" || name[0] == '@':
		return fmt.Errorf("match %q is not a valid group name", match)
	case name[0] == '*':
		return fmt.Errorf("match %q must be exactly \"*\" to match everyone", match)
	case strings.ContainsAny(match, " \t\n\f\r[]"):
		return fmt.Errorf("match %q must not contain whitespace or brackets", match)
	}
	return nil
}

// validateResourceProfileAccess checks that every access entry has a usable, unique match and only references
// keys of resourceProfiles (the Site's resource profiles, or the defaults when the Site sets none).
func validateResourceProfileAccess(
	access []v1beta1.WorkbenchResourceProfileAccess,
	resourceProfiles map[string]*v1beta1.WorkbenchLauncherKubernetesResourcesConfigSection,
) error {
	if len(access) > resourceProfileAccessMaxEntries {
		return fmt.Errorf("workbench resourceProfileAccess must have at most %d entries", resourceProfileAccessMaxEntries)
	}
	seen := make(map[string]bool, len(access))
	for i, entry := range access {
		if err := validateResourceProfileAccessMatch(entry.Match); err != nil {
			return fmt.Errorf("workbench resourceProfileAccess[%d]: %w", i, err)
		}
		switch {
		case seen[entry.Match]:
			return fmt.Errorf("workbench resourceProfileAccess[%d]: duplicate match %q", i, entry.Match)
		case len(entry.ResourceProfiles) == 0:
			return fmt.Errorf("workbench resourceProfileAccess[%d] (match %q): resourceProfiles must not be empty", i, entry.Match)
		case len(entry.ResourceProfiles) > resourceProfileAccessMaxProfiles:
			return fmt.Errorf("workbench resourceProfileAccess[%d] (match %q): resourceProfiles must have at most %d entries",
				i, entry.Match, resourceProfileAccessMaxProfiles)
		}
		seen[entry.Match] = true

		seenProfiles := make(map[string]bool, len(entry.ResourceProfiles))
		for _, name := range entry.ResourceProfiles {
			if seenProfiles[name] {
				return fmt.Errorf("workbench resourceProfileAccess[%d] (match %q): duplicate resource profile %q", i, entry.Match, name)
			}
			seenProfiles[name] = true
			if _, ok := resourceProfiles[name]; !ok {
				return fmt.Errorf(
					"workbench resourceProfileAccess[%d] (match %q): unknown resource profile %q; available profiles: %s",
					i, entry.Match, name, strings.Join(getResourceProfileKeys(resourceProfiles), ", "),
				)
			}
		}
	}
	return nil
}

// buildLauncherKubernetesProfiles returns the launcher.kubernetes.profiles.conf sections and their render order.
// allUsers is the "[*]" section. With no access entries, it is the only section and the order is nil, which renders
// exactly as before resourceProfileAccess existed. Access must already be validated.
func buildLauncherKubernetesProfiles(
	l logr.Logger,
	allUsers v1beta1.WorkbenchLauncherKubernetesProfilesConfigSection,
	access []v1beta1.WorkbenchResourceProfileAccess,
	resourceProfileConfigs map[string]*v1beta1.WorkbenchLauncherKubernetesResourcesConfigSection,
) (map[string]v1beta1.WorkbenchLauncherKubernetesProfilesConfigSection, []string) {
	profiles := map[string]v1beta1.WorkbenchLauncherKubernetesProfilesConfigSection{}
	if len(access) == 0 {
		profiles[resourceProfileAccessMatchAll] = allUsers
		return profiles, nil
	}

	// "[*]" offers the "*" entry's profiles when there is one. A section that doesn't set placement-constraints falls
	// back to the next matching section that does: a group section, an earlier section at the same level, or "[*]".
	// So when any section has constraints, every generated section without its own must clear them.
	hasMatchAll := false
	anyConstrained := false
	for _, entry := range access {
		if entry.Match == resourceProfileAccessMatchAll {
			hasMatchAll = true
			allUsers.ResourceProfiles = entry.ResourceProfiles
		}
		anyConstrained = anyConstrained || anyPlacementConstraints(entry.ResourceProfiles, resourceProfileConfigs)
	}
	anyConstrained = anyConstrained || anyPlacementConstraints(allUsers.ResourceProfiles, resourceProfileConfigs)

	var groups, users []string
	for _, entry := range access {
		resourceProfiles := entry.ResourceProfiles
		if entry.Match == resourceProfileAccessMatchAll {
			continue
		}

		// The profiles renderer writes int fields even when they are zero, so a section that only set
		// resource-profiles would also write allow-unknown-images=0 and allow-custom-resources=0, overriding
		// the "[*]" values for these users. Copy them so the effective values are unchanged. Everything else
		// (images, request ratios, ...) is left unset and inherited from "[*]" by Workbench's per-key merge.
		section := v1beta1.WorkbenchLauncherKubernetesProfilesConfigSection{
			AllowUnknownImages:   allUsers.AllowUnknownImages,
			AllowCustomResources: allUsers.AllowCustomResources,
			ResourceProfiles:     resourceProfiles,
		}
		// The Workbench controller fills in placement-constraints from the section's own profiles. If they have none,
		// the section would inherit another section's constraints, which Workbench offers as a node selector in the
		// New Session dialog, so clear them.
		if anyConstrained && !anyPlacementConstraints(resourceProfiles, resourceProfileConfigs) {
			section.PlacementConstraints = v1beta1.ExplicitlyEmptyList()
		}
		profiles[entry.Match] = section
		if strings.HasPrefix(entry.Match, "@") {
			groups = append(groups, entry.Match)
		} else {
			users = append(users, entry.Match)
		}
	}
	profiles[resourceProfileAccessMatchAll] = allUsers

	if !hasMatchAll {
		l.V(1).Info("workbench resourceProfileAccess has no \"*\" entry; all users keep access to every resource profile unless a more specific entry matches")
	}

	// Write "[*]", then groups, then users, each in list order, so the file reads the way the launcher
	// evaluates it ([user] > [@group] > [*]; later sections win at the same level).
	return profiles, append(groups, users...)
}

// anyPlacementConstraints reports whether any of the named resource profiles sets placement constraints. It counts
// only the entries the Workbench controller writes, so blank or malformed values don't stop a section being cleared.
func anyPlacementConstraints(
	names []string,
	resourceProfileConfigs map[string]*v1beta1.WorkbenchLauncherKubernetesResourcesConfigSection,
) bool {
	for _, name := range names {
		if p := resourceProfileConfigs[name]; p != nil && v1beta1.HasValidPlacementConstraint(p.PlacementConstraints) {
			return true
		}
	}
	return false
}

// getCpuRequestRatio returns the configured CPU request ratio, with kubebuilder default fallback
func getCpuRequestRatio(experimentalFeatures *v1beta1.InternalWorkbenchExperimentalFeatures) string {
	if experimentalFeatures != nil && experimentalFeatures.CpuRequestRatio != "" {
		return experimentalFeatures.CpuRequestRatio
	}
	return "0.6" // Default when experimentalFeatures is nil or field is empty (kubebuilder sets this for new resources)
}

// getMemoryRequestRatio returns the configured memory request ratio, with kubebuilder default fallback
func getMemoryRequestRatio(experimentalFeatures *v1beta1.InternalWorkbenchExperimentalFeatures) string {
	if experimentalFeatures != nil && experimentalFeatures.MemoryRequestRatio != "" {
		return experimentalFeatures.MemoryRequestRatio
	}
	return "0.8" // Default when experimentalFeatures is nil or field is empty (kubebuilder sets this for new resources)
}

// positronInitContainerEnabled returns a pointer to 1 when a Positron Pro
// version is pinned, otherwise nil. The result is written to rserver.conf
// as launcher-positron-init-container-enabled; Workbench's Launcher reads
// it to decide whether to attach the init container to session pods.
// Returning nil (rather than 0) when unset ensures the key is omitted
// from rserver.conf entirely, so older Workbench versions whose strict
// program-options parser rejects unknown keys do not crashloop.
func positronInitContainerEnabled(version string) *int {
	if version == "" {
		return nil
	}
	one := 1
	return &one
}

// positronInitContainerImage returns a pointer to the image name (without
// tag) of the init container that delivers the pinned Positron Pro binary
// to session pods. When no version is pinned, returns nil so the
// rserver.conf key is omitted.
func positronInitContainerImage(version string) *string {
	if version == "" {
		return nil
	}
	image := "posit/workbench-positron-init"
	return &image
}

// positronInitContainerImageTag returns a pointer to the image tag (the
// Positron version) when a version is pinned, otherwise nil so the
// rserver.conf key is omitted.
func positronInitContainerImageTag(version string) *string {
	if version == "" {
		return nil
	}
	return &version
}

// derivePositronExe returns the path that positron.conf `exe` should point
// at. User-supplied Exe always wins; otherwise, when Version is pinned, we
// derive the path the init container delivers to (mirroring the upstream
// Helm chart's default). When neither is set, returns "" so Workbench uses
// its bundled default.
func derivePositronExe(userExe, version string) string {
	if userExe != "" {
		return userExe
	}
	if version != "" {
		return fmt.Sprintf("/usr/lib/rstudio-server/bin/positron-server/%s/bin/positron-server", version)
	}
	return ""
}

// disableWorkbench suspends Workbench by marking the existing Workbench CR with Suspended=true.
// The Workbench controller then removes serving resources (Deployment/Service/Ingress) while
// preserving data resources (PVC, database, secrets).
//
// If no Workbench CR exists yet (Workbench was never enabled), this is a no-op.
// When Workbench is re-enabled, reconcileWorkbench overwrites Suspended back to nil and
// performs a full reconcile.
func (r *SiteReconciler) disableWorkbench(ctx context.Context, req controllerruntime.Request, l logr.Logger) error {
	l = l.WithValues("event", "disable-workbench")

	workbench := &v1beta1.Workbench{}
	if err := r.Get(ctx, client.ObjectKey{Name: req.Name, Namespace: req.Namespace}, workbench); err != nil {
		if apierrors.IsNotFound(err) {
			l.Info("Workbench CR not found, nothing to suspend")
			return nil
		}
		return err
	}

	if workbench.Spec.Suspended != nil && *workbench.Spec.Suspended {
		l.Info("Workbench already suspended")
		return nil
	}

	patch := client.MergeFrom(workbench.DeepCopy())
	suspended := true
	workbench.Spec.Suspended = &suspended
	if err := r.Patch(ctx, workbench, patch); err != nil {
		l.Error(err, "error suspending Workbench CR")
		return err
	}

	l.Info("Workbench CR suspended")
	return nil
}

// cleanupWorkbench deletes the Workbench CR when teardown=true.
//
// WARNING: This is a DESTRUCTIVE operation. Deleting the Workbench CR triggers the Workbench
// finalizer which permanently destroys:
//   - The Workbench database and all its data
//   - All secrets (database credentials, provisioning keys, etc.)
//   - Persistent volumes and claims
//   - All deployed Kubernetes resources
//
// This is triggered by Site.Spec.Workbench.Teardown=true (when Enabled=false).
// Re-enabling Workbench after teardown will start fresh with a new database.
func (r *SiteReconciler) cleanupWorkbench(ctx context.Context, req controllerruntime.Request, l logr.Logger) error {
	l = l.WithValues("event", "cleanup-workbench")

	workbenchKey := client.ObjectKey{Name: req.Name, Namespace: req.Namespace}
	if err := internal.BasicDelete(ctx, r, l, workbenchKey, &v1beta1.Workbench{}); err != nil {
		return err
	}

	return nil
}
