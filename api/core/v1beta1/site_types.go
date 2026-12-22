// SPDX-License-Identifier: MIT
// Copyright (c) 2023-2026 Posit Software, PBC
//+k8s:openapi-gen=true

package v1beta1

import (
	"github.com/posit-dev/team-operator/api/product"
	corev1 "k8s.io/api/core/v1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	KubernetesInstanceLabelKey          = "app.kubernetes.io/instance"
	KubernetesMetadataNameKey           = "kubernetes.io/metadata.name"
	KubernetesNameLabelKey              = "app.kubernetes.io/name"
	LauncherInstanceIDKey               = "launcher-instance-id"
	ManagedByLabelKey                   = "app.kubernetes.io/managed-by"
	ManagedByLabelValue                 = "team-operator"
	SiteLabelKey                        = "posit.team/site"
	ComponentLabelKey                   = "posit.team/component"
	ComponentLabelValueConnect          = "connect"
	ComponentLabelValueConnectSession   = "connect-session"
	ComponentLabelValueWorkbench        = "workbench"
	ComponentLabelValueWorkbenchSession = "workbench-session"
)

// SiteSpec defines the desired state of Site
type SiteSpec struct {
	// AwsAccountId is the account Id for this AWS Account. It is used to create EKS-to-IAM annotations
	AwsAccountId string `json:"awsAccountId,omitempty"`

	// ClusterDate is the date id (YYYYmmdd) for the cluster. It is used to create EKS-to-IAM annotations
	ClusterDate string `json:"clusterDate,omitempty"`

	// WorkloadCompoundName is the name for the workload
	WorkloadCompoundName string `json:"workloadCompoundName,omitempty"`

	// Domain is the core domain name associated with the Posit Team Site
	Domain string `json:"domain"`

	// SecretType is the type of secret that we should use to store values (i.e. database passwords)
	// *NOTE*: this field is deprecated and will be removed in the future
	// +optional
	SecretType product.SiteSecretType `json:"secretType"`

	// Flightdeck contains Flightdeck configuration
	Flightdeck InternalFlightdeckSpec `json:"flightdeck,omitempty"`

	// PackageManager contains Posit Package Manager configuration
	PackageManager InternalPackageManagerSpec `json:"packageManager,omitempty"`

	// Connect contains Posit Connect configuration
	Connect InternalConnectSpec `json:"connect,omitempty"`

	// Workbench contains Posit Workbench configuration
	Workbench InternalWorkbenchSpec `json:"workbench,omitempty"`

	// Chronicle contains Posit Chronicle configuration
	Chronicle InternalChronicleSpec `json:"chronicle,omitempty"`

	// Keycloak contains the Keycloak configuration details
	Keycloak InternalKeycloakSpec `json:"keycloak,omitempty"`

	// IngressClass is the ingress class to be used when creating ingress routes
	IngressClass string `json:"ingressClass,omitempty"`

	// IngressAnnotations is a set of annotations to be applied to all ingress routes
	IngressAnnotations map[string]string `json:"ingressAnnotations,omitempty"`

	// ImagePullSecrets is a set of image pull secrets to use for all image pulls. These names / secrets
	// must already exist in the namespace in question.
	ImagePullSecrets []string `json:"imagePullSecrets,omitempty"`

	// VolumeSource is a definition of where volumes should be created from. Usually a site targets a single
	// shared resource (i.e. FSx instance) to provision all of its shared data
	VolumeSource VolumeSource `json:"volumeSource,omitempty"`

	// SharedDirectory is the name of a directory mounted into Workbench and Connect at /mnt/<sharedDirectory>. It should
	// NOT contain any slashes.
	SharedDirectory string `json:"sharedDirectory,omitempty"`

	// VolumeSubdirJobOff turns off the VolumeSubdir provisioning kubernetes job
	VolumeSubdirJobOff bool `json:"volumeSubdirJobOff,omitempty"`

	// ExtraSiteServiceAccounts will be prefixed by "<siteName>-" and created as service accounts in Kubernetes
	ExtraSiteServiceAccounts []ServiceAccountConfig `json:"extraSiteServiceAccounts,omitempty"`

	// Secret configures the secret management for this Site
	Secret SecretConfig `json:"secret,omitempty"`

	// WorkloadSecret configures the managed persistent secret for the entire workload account
	WorkloadSecret SecretConfig `json:"workloadSecret,omitempty"`

	DisablePrePullImages bool `json:"disablePrePullImages,omitempty"`

	// MainDatabaseCredentialSecret configures the secret used for storing the main database credentials
	MainDatabaseCredentialSecret SecretConfig `json:"mainDatabaseCredentialSecret,omitempty"`

	DropDatabaseOnTeardown bool `json:"dropDatabaseOnTearDown,omitempty"`

	Debug     bool              `json:"debug,omitempty"`
	LogFormat product.LogFormat `json:"logFormat,omitempty"`

	// +kubebuilder:validation:Maximum=100
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:default=100
	// +kubebuilder:validation:Type=integer
	NetworkTrust NetworkTrust `json:"networkTrust,omitempty"`

	// PackageManagerUrl specifies the Package Manager URL for Workbench to use
	// If empty, Workbench will use the local Package Manager URL by default
	PackageManagerUrl string `json:"packageManagerUrl,omitempty"`

	// EFSEnabled indicates whether EFS is enabled for this site
	// When true, network policies will allow workbench sessions to access EFS mount targets
	EFSEnabled bool `json:"efsEnabled,omitempty"`

	// VPCCIDR is the CIDR block for the VPC, used for EFS network policies
	VPCCIDR string `json:"vpcCIDR,omitempty"`

	// EnableFQDNHealthChecks controls whether Grafana Alloy generates FQDN-based health check targets
	// for this site's products. When false, only internal cluster health checks are generated.
	// Defaults to true.
	// +kubebuilder:default=true
	EnableFQDNHealthChecks *bool `json:"enableFqdnHealthChecks,omitempty"`
}

type ServiceAccountConfig struct {
	NameSuffix  string            `json:"nameSuffix,omitempty"`
	Annotations map[string]string `json:"annotations,omitempty"`
}

type SiteDomainType string

const (
	SiteSubDomain  SiteDomainType = ""
	SiteDashDomain                = "dash"
)

type AzureFilesConfig struct {
	// StorageClassName is the name of the Kubernetes StorageClass that uses the Azure Files CSI driver
	StorageClassName string `json:"storageClassName,omitempty"`

	// ShareSizeGiB is the size of the Azure File Share to create
	ShareSizeGiB int `json:"shareSizeGiB,omitempty"`
}

// InternalFlightdeckSpec configures Flightdeck within a Site.
// Flightdeck is stateless, so there is no Teardown field: disabling removes all resources
// immediately (equivalent to teardown for stateful products).
type InternalFlightdeckSpec struct {
	// Enabled controls whether Flightdeck is deployed. Defaults to true if not specified.
	// Set to false to explicitly disable Flightdeck deployment.
	// +optional
	Enabled *bool `json:"enabled,omitempty"`

	// Image is the container image for Flightdeck.
	// Can be a tag (e.g., "v1.2.3") which will be combined with the default registry,
	// or a full image path (e.g., "my-registry.io/flightdeck:v1.0.0").
	// Defaults to "docker.io/posit/ptd-flightdeck:latest" if not specified.
	// +optional
	Image string `json:"image,omitempty"`

	// ImagePullPolicy controls when the kubelet pulls the image
	ImagePullPolicy corev1.PullPolicy `json:"imagePullPolicy,omitempty"`

	// Replicas is the number of Flightdeck pods to run
	Replicas int `json:"replicas,omitempty"`

	// TopologySpreadConstraints controls how Flightdeck pods are spread across topology domains
	// (for example architectures or zones). If a constraint omits labelSelector, the operator
	// fills in a selector matching this component's pods. For Deployments, matchLabelKeys defaults
	// to ["pod-template-hash"] when empty so old ReplicaSet pods are ignored during rollouts.
	// To spread several components together, see docs/guides/topology-spread.md.
	// +optional
	// +kubebuilder:validation:XValidation:rule="self.all(c, c.maxSkew >= 1 && c.topologyKey != '')",message="each constraint needs maxSkew >= 1 and a non-empty topologyKey"
	// +kubebuilder:validation:XValidation:rule="self.all(c, !has(c.minDomains) || (c.minDomains >= 1 && c.whenUnsatisfiable == 'DoNotSchedule'))",message="minDomains must be >= 1 and requires whenUnsatisfiable: DoNotSchedule"
	TopologySpreadConstraints []corev1.TopologySpreadConstraint `json:"topologySpreadConstraints,omitempty"`

	// FeatureEnabler controls which features are enabled in Flightdeck
	FeatureEnabler FeatureEnablerConfig `json:"featureEnabler,omitempty"`

	// LogLevel sets the logging verbosity (debug, info, warn, error)
	// +kubebuilder:default="info"
	LogLevel string `json:"logLevel,omitempty"`

	// LogFormat sets the log output format (text, json)
	// +kubebuilder:default="text"
	LogFormat string `json:"logFormat,omitempty"`
}

type FeatureEnablerConfig struct {
	// ShowConfig enables the configuration page
	// +kubebuilder:default=false
	ShowConfig bool `json:"showConfig,omitempty"`

	// ShowAcademy enables the academy page
	// +kubebuilder:default=false
	ShowAcademy bool `json:"showAcademy,omitempty"`
}

type InternalPackageManagerSpec struct {
	// Probes configures the startup, readiness and liveness probes of the Package Manager server container. Each is
	// merged over the operator's default: fields that are set win, the rest keep the default.
	// The Site CRD leaves this schemaless to stay under the 256 KiB client-side apply limit; the field is validated
	// when it is copied to the product resource.
	// +kubebuilder:validation:Schemaless
	// +kubebuilder:pruning:PreserveUnknownFields
	// +optional
	Probes *ProbesSpec `json:"probes,omitempty"`

	// Enabled controls whether Package Manager is running. Defaults to true.
	// Setting to false suspends Package Manager: stops pods and removes ingress/service,
	// but preserves PVC, database, and secrets so data is retained.
	// Re-enabling restores full service without data loss.
	// +kubebuilder:default=true
	// +optional
	Enabled *bool `json:"enabled,omitempty"`

	// Teardown permanently destroys all Package Manager resources including the database,
	// secrets, and persistent volume claim. Only takes effect when Enabled is false.
	// Re-enabling after teardown starts fresh with a new empty database.
	// +kubebuilder:default=false
	// +optional
	Teardown *bool `json:"teardown,omitempty"`

	License product.LicenseSpec `json:"license,omitempty"`

	Volume *product.VolumeSpec `json:"volume,omitempty"`

	NodeSelector map[string]string `json:"nodeSelector,omitempty"`

	// TopologySpreadConstraints controls how Package Manager pods are spread across topology domains
	// (for example architectures or zones). If a constraint omits labelSelector, the operator
	// fills in a selector matching this component's pods. For Deployments, matchLabelKeys defaults
	// to ["pod-template-hash"] when empty so old ReplicaSet pods are ignored during rollouts.
	// To spread several components together, see docs/guides/topology-spread.md.
	// Composes with the operator's built-in hostname-keyed soft anti-affinity.
	// +optional
	// +kubebuilder:validation:XValidation:rule="self.all(c, c.maxSkew >= 1 && c.topologyKey != '')",message="each constraint needs maxSkew >= 1 and a non-empty topologyKey"
	// +kubebuilder:validation:XValidation:rule="self.all(c, !has(c.minDomains) || (c.minDomains >= 1 && c.whenUnsatisfiable == 'DoNotSchedule'))",message="minDomains must be >= 1 and requires whenUnsatisfiable: DoNotSchedule"
	TopologySpreadConstraints []corev1.TopologySpreadConstraint `json:"topologySpreadConstraints,omitempty"`

	// Resources sets the server container's resource requests/limits.
	// If unset, product defaults are applied. Setting this replaces the defaults entirely.
	Resources *corev1.ResourceRequirements `json:"resources,omitempty"`

	// Deprecated: use envVars instead. If the same variable name is set in both
	// addEnv and envVars, envVars takes precedence: it is rendered after addEnv,
	// and Kubernetes resolves a duplicate env var name to the last occurrence.
	AddEnv map[string]string `json:"addEnv,omitempty"`

	EnvVars []corev1.EnvVar `json:"envVars,omitempty"`

	Image string `json:"image,omitempty"`

	ImagePullPolicy corev1.PullPolicy `json:"imagePullPolicy,omitempty"`

	// Command overrides the container's entrypoint command. If unset (along with Args),
	// defaults to the historical "tini -- /usr/local/bin/startup.sh" wrapper for
	// backwards compatibility with existing deployments.
	// +optional
	Command []string `json:"command,omitempty"`

	// Args overrides the container's command arguments. If unset (along with Command),
	// defaults to the historical "tini -- /usr/local/bin/startup.sh" wrapper for
	// backwards compatibility with existing deployments.
	// +optional
	Args []string `json:"args,omitempty"`

	S3Bucket string `json:"s3Bucket,omitempty"`

	Replicas int `json:"replicas,omitempty"`

	// +kubebuilder:default=packagemanager
	DomainPrefix string `json:"domainPrefix,omitempty"`

	// BaseDomain overrides site.Spec.Domain for this product's URL construction.
	// When set, the product URL will be: domainPrefix.baseDomain
	// +optional
	BaseDomain string `json:"baseDomain,omitempty"`

	// GitSSHKeys defines SSH key configurations for Git authentication in Package Manager
	// These SSH keys will be made available to Package Manager for Git Builders
	// +optional
	GitSSHKeys []SSHKeyConfig `json:"gitSSHKeys,omitempty"`

	// AzureFiles configures Azure Files integration for persistent storage
	// +optional
	AzureFiles *AzureFilesConfig `json:"azureFiles,omitempty"`

	// AdditionalConfig allows appending arbitrary gcfg config content to the generated config.
	// +optional
	AdditionalConfig string `json:"additionalConfig,omitempty"`

	// Auth configures OIDC authentication for Package Manager's web UI
	// +optional
	Auth *AuthSpec `json:"auth,omitempty"`

	// OIDCClientSecretKey is the key in the vault for the OIDC client secret
	// +optional
	OIDCClientSecretKey string `json:"oidcClientSecretKey,omitempty"`
}

type InternalConnectSpec struct {
	// Probes configures the startup, readiness and liveness probes of the Connect server container. Each is
	// merged over the operator's default: fields that are set win, the rest keep the default.
	// The Site CRD leaves this schemaless to stay under the 256 KiB client-side apply limit; the field is validated
	// when it is copied to the product resource.
	// +kubebuilder:validation:Schemaless
	// +kubebuilder:pruning:PreserveUnknownFields
	// +optional
	Probes *ProbesSpec `json:"probes,omitempty"`

	// Enabled controls whether Connect is running. Defaults to true.
	// Setting to false suspends Connect: stops pods and removes ingress/service,
	// but preserves PVC, database, and secrets so data is retained.
	// Re-enabling restores full service without data loss.
	// +kubebuilder:default=true
	// +optional
	Enabled *bool `json:"enabled,omitempty"`

	// Teardown permanently destroys all Connect resources including the database,
	// secrets, and persistent volume claim. Only takes effect when Enabled is false.
	// Re-enabling after teardown starts fresh with a new empty database.
	// +kubebuilder:default=false
	// +optional
	Teardown *bool `json:"teardown,omitempty"`

	License product.LicenseSpec `json:"license,omitempty"`

	Volume *product.VolumeSpec `json:"volume,omitempty"`

	// AdditionalVolumes represents additional VolumeSpec's that can be defined for Connect
	AdditionalVolumes []product.VolumeSpec `json:"additionalVolumes,omitempty"`

	NodeSelector map[string]string `json:"nodeSelector,omitempty"`

	// TopologySpreadConstraints controls how Connect pods are spread across topology domains
	// (for example architectures or zones). If a constraint omits labelSelector, the operator
	// fills in a selector matching this component's pods. For Deployments, matchLabelKeys defaults
	// to ["pod-template-hash"] when empty so old ReplicaSet pods are ignored during rollouts.
	// To spread several components together, see docs/guides/topology-spread.md.
	// Composes with the operator's built-in hostname-keyed soft anti-affinity.
	// +optional
	// +kubebuilder:validation:XValidation:rule="self.all(c, c.maxSkew >= 1 && c.topologyKey != '')",message="each constraint needs maxSkew >= 1 and a non-empty topologyKey"
	// +kubebuilder:validation:XValidation:rule="self.all(c, !has(c.minDomains) || (c.minDomains >= 1 && c.whenUnsatisfiable == 'DoNotSchedule'))",message="minDomains must be >= 1 and requires whenUnsatisfiable: DoNotSchedule"
	TopologySpreadConstraints []corev1.TopologySpreadConstraint `json:"topologySpreadConstraints,omitempty"`

	// Resources sets the server container's resource requests/limits.
	// If unset, product defaults are applied. Setting this replaces the defaults entirely.
	Resources *corev1.ResourceRequirements `json:"resources,omitempty"`

	Auth AuthSpec `json:"auth,omitempty"`

	// RegisterOnFirstLogin controls whether new users are automatically registered
	// when they first log in via OAuth2/OIDC. Only applies when auth type is "oidc".
	RegisterOnFirstLogin *bool `json:"registerOnFirstLogin,omitempty"`

	// Deprecated: use envVars instead. If the same variable name is set in both
	// addEnv and envVars, envVars takes precedence: it is rendered after addEnv,
	// and Kubernetes resolves a duplicate env var name to the last occurrence.
	AddEnv map[string]string `json:"addEnv,omitempty"`

	EnvVars []corev1.EnvVar `json:"envVars,omitempty"`

	Image string `json:"image,omitempty"`

	SessionImage string `json:"sessionImage,omitempty"`

	ImagePullPolicy corev1.PullPolicy `json:"imagePullPolicy,omitempty"`

	// Command overrides the container's entrypoint command. If unset (along with Args),
	// defaults to the historical "tini -- /usr/local/bin/startup.sh" wrapper for
	// backwards compatibility with existing deployments.
	// +optional
	Command []string `json:"command,omitempty"`

	// Args overrides the container's command arguments. If unset (along with Command),
	// defaults to the historical "tini -- /usr/local/bin/startup.sh" wrapper for
	// backwards compatibility with existing deployments.
	// +optional
	Args []string `json:"args,omitempty"`

	Databricks *DatabricksConfig `json:"databricks,omitempty"`

	LoggedInWarning string `json:"loggedInWarning,omitempty"`

	PublicWarning string `json:"publicWarning,omitempty"`

	Replicas int `json:"replicas,omitempty"`

	ExperimentalFeatures *InternalConnectExperimentalFeatures `json:"experimentalFeatures,omitempty"`

	// +kubebuilder:default=connect
	DomainPrefix string `json:"domainPrefix,omitempty"`

	// BaseDomain overrides site.Spec.Domain for this product's URL construction.
	// When set, the product URL will be: domainPrefix.baseDomain
	// +optional
	BaseDomain string `json:"baseDomain,omitempty"`

	// GPUSettings allows configuring GPU resource requests and limits
	GPUSettings *GPUSettings `json:"gpuSettings,omitempty"`

	DatabaseSettings *DatabaseSettings `json:"databaseSettings,omitempty"`

	// +kubebuilder:default=2
	// +kubebuilder:validation:Minimum=0
	ScheduleConcurrency int `json:"scheduleConcurrency,omitempty"`

	// AdditionalRuntimeImages specifies additional runtime images to append to the defaults
	// for Connect off-host execution
	// +optional
	AdditionalRuntimeImages []ConnectRuntimeImageSpec `json:"additionalRuntimeImages,omitempty"`

	// AdditionalConfig allows appending arbitrary gcfg config content to the generated config.
	// +optional
	AdditionalConfig string `json:"additionalConfig,omitempty"`
}

type DatabaseSettings struct {
	Schema                string `json:"schema,omitempty"`
	InstrumentationSchema string `json:"instrumentationSchema,omitempty"`
}

type GPUSettings struct {
	NvidiaGPULimit    int `json:"nvidiaGPULimit,omitempty"`
	MaxNvidiaGPULimit int `json:"maxNvidiaGPULimit,omitempty"`
	AMDGPULimit       int `json:"amdGPULimit,omitempty"`
	MaxAMDGPULimit    int `json:"maxAMDGPULimit,omitempty"`
}

type InternalConnectExperimentalFeatures struct {
	// MailSender enables SMTP and sets the sender email address
	MailSender string `json:"mailSender,omitempty"`

	// MailDisplayName Is the display name of the server in the email subject
	MailDisplayName string `json:"mailDisplayName,omitempty"`

	// MailTarget sets the target email address. Can be useful for avoiding junk mail
	MailTarget string `json:"mailTarget,omitempty"`

	// DsnSecret is a key for the default SiteSecretType to embed in sessions as a DSN (/etc/odbc.ini)
	DsnSecret string `json:"dsnSecret,omitempty"`

	// SessionEnvVars is a map of environment variables to set in the session pods
	SessionEnvVars []corev1.EnvVar `json:"sessionEnvVars,omitempty"`

	// SessionImagePullPolicy is the image pull policy for session pods
	SessionImagePullPolicy corev1.PullPolicy `json:"sessionImagePullPolicy,omitempty"`

	// SessionServiceAccountName is the name of the service account to use as default for ALL session pods.
	// This can be overwritten in the UI
	SessionServiceAccountName string `json:"sessionServiceAccountName,omitempty"`

	// ChronicleSidecarProductApiKeyEnabled assumes the api key for this product has been added to a secret and
	// injects the secret as an environment variable to the sidecar
	ChronicleSidecarProductApiKeyEnabled bool `json:"chronicleSidecarProductApiKeyEnabled,omitempty"`
}

// +kubebuilder:validation:XValidation:rule="!has(self.loadBalancingEnabled) || self.loadBalancingEnabled || !has(self.replicas) || self.replicas <= 1",message="replicas must be 1 or unset when loadBalancingEnabled is false"
type InternalWorkbenchSpec struct {
	// Probes configures the startup, readiness and liveness probes of the Workbench server container. Each is
	// merged over the operator's default: fields that are set win, the rest keep the default.
	// The Site CRD leaves this schemaless to stay under the 256 KiB client-side apply limit; the field is validated
	// when it is copied to the product resource.
	// +kubebuilder:validation:Schemaless
	// +kubebuilder:pruning:PreserveUnknownFields
	// +optional
	Probes *ProbesSpec `json:"probes,omitempty"`

	// Enabled controls whether Workbench is running. Defaults to true.
	// Setting to false suspends Workbench: stops pods and removes ingress/service,
	// but preserves PVC, database, and secrets so data is retained.
	// Re-enabling restores full service without data loss.
	// +kubebuilder:default=true
	// +optional
	Enabled *bool `json:"enabled,omitempty"`

	// Teardown permanently destroys all Workbench resources including the database,
	// secrets, and persistent volume claim. Only takes effect when Enabled is false.
	// Re-enabling after teardown starts fresh with a new empty database.
	// +kubebuilder:default=false
	// +optional
	Teardown *bool `json:"teardown,omitempty"`

	// LoadBalancingEnabled controls Workbench load balancing with shared storage. Defaults to true.
	// Setting to false turns off load balancing in Workbench and stops the operator from provisioning
	// the shared-storage volume. A shared-storage volume that already exists is not deleted.
	// More than one replica needs load balancing, so false is rejected when replicas is above 1.
	// +kubebuilder:default=true
	// +optional
	LoadBalancingEnabled *bool `json:"loadBalancingEnabled,omitempty"`

	Databricks map[string]DatabricksConfig `json:"databricks,omitempty"`

	Snowflake SnowflakeConfig `json:"snowflake,omitempty"`

	License product.LicenseSpec `json:"license,omitempty"`

	Volume *product.VolumeSpec `json:"volume,omitempty"`

	// AdditionalVolumes represents additional VolumeSpec's that can be defined for Workbench
	AdditionalVolumes []product.VolumeSpec `json:"additionalVolumes,omitempty"`

	// NodeSelector that is applied universally to server and sessions
	NodeSelector map[string]string `json:"nodeSelector,omitempty"`

	// TopologySpreadConstraints controls how Workbench server pods are spread across topology
	// domains (server pods only, not sessions). If a constraint omits labelSelector, the operator
	// fills in a selector matching the Workbench server pods. matchLabelKeys defaults to
	// ["pod-template-hash"] when empty so old ReplicaSet pods are ignored during rollouts.
	// To spread several components together, see docs/guides/topology-spread.md.
	// Composes with the operator's built-in hostname-keyed soft anti-affinity.
	// +optional
	// +kubebuilder:validation:XValidation:rule="self.all(c, c.maxSkew >= 1 && c.topologyKey != '')",message="each constraint needs maxSkew >= 1 and a non-empty topologyKey"
	// +kubebuilder:validation:XValidation:rule="self.all(c, !has(c.minDomains) || (c.minDomains >= 1 && c.whenUnsatisfiable == 'DoNotSchedule'))",message="minDomains must be >= 1 and requires whenUnsatisfiable: DoNotSchedule"
	TopologySpreadConstraints []corev1.TopologySpreadConstraint `json:"topologySpreadConstraints,omitempty"`

	// Resources sets the server container's resource requests/limits.
	// If unset, product defaults are applied. Setting this replaces the defaults entirely.
	Resources *corev1.ResourceRequirements `json:"resources,omitempty"`

	// Tolerations that are applied universally to server and sessions
	Tolerations []corev1.Toleration `json:"tolerations,omitempty"`

	// SessionTolerations are tolerations applied only to session pods (not the main workbench server)
	SessionTolerations []corev1.Toleration `json:"sessionTolerations,omitempty"`

	CreateUsersAutomatically bool `json:"createUsersAutomatically,omitempty"`

	// AdminGroups specifies a list of groups that will have admin access to the Workbench administrative dashboard
	// These groups will be joined into a comma-delimited string for the admin-group configuration
	// If not specified, defaults to ["workbench-admin"]
	AdminGroups []string `json:"adminGroups,omitempty"`

	// AdminSuperuserGroups specifies a list of groups that will have superuser access to the Workbench administrative dashboard
	// These groups will be joined into a comma-delimited string for the admin-superuser-group configuration
	// If not specified, no superuser groups will be configured
	AdminSuperuserGroups []string `json:"adminSuperuserGroups,omitempty"`

	// Deprecated: use envVars instead. If the same variable name is set in both
	// addEnv and envVars, envVars takes precedence: it is rendered after addEnv,
	// and Kubernetes resolves a duplicate env var name to the last occurrence.
	AddEnv map[string]string `json:"addEnv,omitempty"`

	EnvVars []corev1.EnvVar `json:"envVars,omitempty"`

	Auth AuthSpec `json:"auth,omitempty"`

	Image string `json:"image,omitempty"`

	ImagePullPolicy corev1.PullPolicy `json:"imagePullPolicy,omitempty"`

	// RSessionWhich sets rsession-which-r in rserver.conf: the R executable Workbench uses by default
	// (e.g. "/opt/R/4.4.1/bin/R"). If empty, Workbench picks its own default.
	// See: https://docs.posit.co/ide/server-pro/admin/r/configuring_default.html
	// +optional
	RSessionWhich string `json:"rsessionWhich,omitempty"`

	// SessionTimeoutKillHours is the session-timeout-kill-hours value for every IDE that supports it
	// (RStudio Pro, VS Code and Positron Pro). It applies only where the IDE's own value is unset;
	// the per-IDE value always wins. For RStudio, the per-IDE value is session-timeout-kill-hours
	// in additionalSessionConfigs["rsession.conf"]. Jupyter has no matching setting.
	// 0 turns the timeout off. If unset, the per-IDE value or default applies.
	// +optional
	// +kubebuilder:validation:Minimum=0
	SessionTimeoutKillHours *int `json:"sessionTimeoutKillHours,omitempty"`

	// DefaultSessionImage is the default Workbench session image. It may carry an optional "::Label" suffix
	// (e.g. "registry.io/image:tag::Friendly Name") that Workbench shows in the New Session image picker.
	// The label is stripped wherever a bare image reference is needed (e.g. default-container-image, image prepull).
	DefaultSessionImage string `json:"defaultSessionImage,omitempty"`

	// ExtraSessionImages are additional Workbench session images users can select. Each entry may carry an
	// optional "::Label" suffix (e.g. "registry.io/image:tag::Friendly Name") that Workbench shows in the
	// New Session image picker instead of the image URL. Labeled and unlabeled entries can be mixed.
	ExtraSessionImages []string `json:"extraSessionImages,omitempty"`

	// SessionInitContainerImageName specifies the init container image name for Workbench sessions
	SessionInitContainerImageName string `json:"sessionInitContainerImageName,omitempty"`

	// SessionInitContainerImageTag specifies the init container image tag for Workbench sessions
	SessionInitContainerImageTag string `json:"sessionInitContainerImageTag,omitempty"`

	Replicas int `json:"replicas,omitempty"`

	// ExperimentalFeatures allows enabling miscellaneous experimental features for workbench
	ExperimentalFeatures *InternalWorkbenchExperimentalFeatures `json:"experimentalFeatures,omitempty"`

	VsCodeExtensions []string `json:"vsCodeExtensions,omitempty"`

	VsCodeUserSettings map[string]*apiextensionsv1.JSON `json:"vsCodeUserSettings,omitempty"`

	PositronSettings PositronConfig `json:"positronConfig,omitempty"`

	VSCodeSettings VSCodeConfig `json:"vsCodeConfig,omitempty"`

	ApiSettings ApiSettingsConfig `json:"apiSettings,omitempty"`

	// +kubebuilder:default=workbench
	DomainPrefix string `json:"domainPrefix,omitempty"`

	// BaseDomain overrides site.Spec.Domain for this product's URL construction.
	// When set, the product URL will be: domainPrefix.baseDomain
	// +optional
	BaseDomain string `json:"baseDomain,omitempty"`

	// Workbench Auth/Login Landing Page Customization HTML
	AuthLoginPageHtml string `json:"authLoginPageHtml,omitempty"`

	// AuditedJobs configures Workbench Audited Jobs for tracking execution details
	// alongside job output, including digital signatures and environment data.
	// Requires the Advanced product tier.
	// See: https://docs.posit.co/ide/server-pro/admin/auditing_and_monitoring/audited_workbench_jobs.html
	// +optional
	AuditedJobs *AuditedJobsConfig `json:"auditedJobs,omitempty"`

	// JupyterConfig contains Jupyter configuration for Workbench
	JupyterConfig *WorkbenchJupyterConfig `json:"jupyterConfig,omitempty"`

	// AdditionalConfigs allows appending arbitrary content to Workbench server config files.
	// Keys are config file names (e.g., "rserver.conf", "launcher.conf").
	// +optional
	AdditionalConfigs map[string]string `json:"additionalConfigs,omitempty"`

	// AdditionalSessionConfigs allows appending arbitrary content to Workbench session config files.
	// Keys are config file names (e.g., "rsession.conf", "repos.conf").
	// +optional
	AdditionalSessionConfigs map[string]string `json:"additionalSessionConfigs,omitempty"`

	// SessionLabels configures automatic label injection onto session pods.
	// When present, the session label controller is active for this site. Omit to disable.
	// +optional
	SessionLabels *SessionLabelsConfig `json:"sessionLabels,omitempty"`

	// SCIM configures SCIM user provisioning for Workbench.
	// Requires SSO (OIDC or SAML) to be configured.
	// +optional
	SCIM *WorkbenchSCIMConfig `json:"scim,omitempty"`
}

// WorkbenchSCIMConfig configures SCIM user provisioning for Workbench.
type WorkbenchSCIMConfig struct {
	// Enabled controls whether SCIM provisioning is active.
	// +kubebuilder:default=false
	Enabled bool `json:"enabled"`

	// TokenSecretName is the name of a pre-existing Kubernetes Secret in the same
	// namespace that contains the SCIM bearer token.
	// The secret must have a key named "token".
	// If not specified and Enabled is true, the operator generates a random token
	// and stores it in a Secret named "<workbench-name>-scim-token".
	// +optional
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	TokenSecretName string `json:"tokenSecretName,omitempty"`
}

// The default profile keys in this rule must match defaultWorkbenchResourceProfiles() in
// internal/controller/core/site_controller_workbench.go (TestDefaultWorkbenchResourceProfilesMatchCEL checks this).
// +kubebuilder:validation:XValidation:rule="!has(self.resourceProfileAccess) || self.resourceProfileAccess.all(a, a.resourceProfiles.all(p, has(self.resourceProfiles) && size(self.resourceProfiles) > 0 ? p in self.resourceProfiles : p in ['default', 'medium', 'zz-large']))",message="resourceProfileAccess references a profile not defined in resourceProfiles (or the defaults when unset)"
type InternalWorkbenchExperimentalFeatures struct {
	EnableManagedCredentialJobs bool `json:"enableManagedCredentialJobs,omitempty"`

	// NonRoot enables "maximally rootless" operation (as much as workbench can allow at present)
	NonRoot bool `json:"nonRoot,omitempty"`

	// SessionServiceAccountName is the name of the service account to use for ALL session pods
	SessionServiceAccountName string `json:"sessionServiceAccountName,omitempty"`

	// SessionEnvVars is a map of environment variables to set in the session pods
	SessionEnvVars []corev1.EnvVar `json:"sessionEnvVars,omitempty"`

	// SessionImagePullPolicy is the image pull policy for session pods
	SessionImagePullPolicy corev1.PullPolicy `json:"sessionImagePullPolicy,omitempty"`

	// PrivilegedSessions toggles whether Workbench sessions should be started in "privileged" mode. This is useful
	// if trying to run "docker in docker" for example. Eventually we will work to make "docker in docker" an
	// unprivileged operation as well!
	PrivilegedSessions bool `json:"privilegedSessions,omitempty"`

	// DatabricksForceEnabled enforces that the Databricks pane should be enabled, even if there are no sets of
	// managed credentials in use
	DatabricksForceEnabled bool `json:"databricksForceEnabled,omitempty"`

	// DsnSecret is a key for the default SiteSecretType to embed in sessions as a DSN (/etc/odbc.ini)
	DsnSecret string `json:"dsnSecret,omitempty"`

	// WwwThreadPoolSize is an advanced configuration for the scalability of the Workbench web server. Defaults to 16
	WwwThreadPoolSize *int `json:"wwwThreadPoolSize,omitempty"`

	// ReadinessProbePath overrides the HTTP path used by the Workbench readiness probe.
	// Superseded by probes.readiness.httpGet.path, which wins when both are set; kept so existing Sites keep working.
	// Defaults to "/health-check". The probe is unauthenticated; any override must point to
	// an endpoint that does not require auth and returns a 2xx-3xx status, otherwise the pod
	// will never become ready. Must start with "/".
	// +optional
	// +kubebuilder:validation:Pattern=`^/`
	ReadinessProbePath *string `json:"readinessProbePath,omitempty"`

	FirstProjectTemplatePath string `json:"firstProjectTemplatePath,omitempty"`

	LauncherSessionsProxyTimeoutSeconds *int `json:"launcherSessionsProxyTimeoutSecs,omitempty"`

	// VsCodeExtensionsDir is a path to a shared path where extensions (if any) will be sourced from
	VsCodeExtensionsDir string `json:"vsCodeExtensionsDir,omitempty"`

	// ResourceProfiles for use by Workbench. If not provided, a default will be used
	ResourceProfiles map[string]*WorkbenchLauncherKubernetesResourcesConfigSection `json:"resourceProfiles,omitempty"`

	// ResourceProfileAccess restricts which ResourceProfiles are offered to which users and groups. Each entry
	// renders a section of launcher.kubernetes.profiles.conf keyed by Match. A "*" entry replaces the resource
	// profiles offered to everyone; without one, everyone gets every profile. Workbench resolves each key
	// per user with [user] > [@group] > [*] precedence; among sections of the same kind, the later one in the file
	// wins.
	// Every referenced profile must be a key of ResourceProfiles (or of the default profiles when unset).
	// +optional
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=64
	// +kubebuilder:validation:XValidation:rule="self.all(x, self.exists_one(y, y.match == x.match))",message="match values must be unique"
	ResourceProfileAccess []WorkbenchResourceProfileAccess `json:"resourceProfileAccess,omitempty"`

	// CpuRequestRatio defines the ratio of CPU requests to limits for session pods
	// Value must be a decimal number between 0 and 1 (e.g., "0.6" means requests are 60% of limits)
	// Defaults to "0.6" if not specified
	// +kubebuilder:validation:Pattern=`^(0(\.[0-9]+)?|1(\.0+)?)$`
	// +kubebuilder:default="0.6"
	CpuRequestRatio string `json:"cpuRequestRatio,omitempty"`

	// MemoryRequestRatio defines the ratio of memory requests to limits for session pods
	// Value must be a decimal number between 0 and 1 (e.g., "0.8" means requests are 80% of limits)
	// Defaults to "0.8" if not specified
	// +kubebuilder:validation:Pattern=`^(0(\.[0-9]+)?|1(\.0+)?)$`
	// +kubebuilder:default="0.8"
	MemoryRequestRatio string `json:"memoryRequestRatio,omitempty"`

	// SessionSaveActionDefault determines whether .Rdata files should be saved automatically. Default is "no"
	SessionSaveActionDefault SessionSaveAction `json:"sessionSaveActionDefault,omitempty"`

	VsCodePath string `json:"vsCodePath,omitempty"`

	// LauncherEnvPath allows customization of the PATH environment variable for launcher sessions
	LauncherEnvPath string `json:"launcherEnvPath,omitempty"`

	// ChronicleSidecarProductApiKeyEnabled assumes the api key for this product has been added to a secret and
	// injects the secret as an environment variable to the sidecar
	ChronicleSidecarProductApiKeyEnabled bool `json:"chronicleSidecarProductApiKeyEnabled,omitempty"`

	// ForceAdminUiEnabled forces the configuration manager UI to be enabled even when Workbench has it disabled
	// by default when running on Kubernetes
	ForceAdminUiEnabled bool `json:"forceAdminUiEnabled,omitempty"`

	// AuditDatabaseEnabled provisions Workbench's Audit Database: a second Postgres database,
	// distinct from the internal database, that stores historical session and usage data.
	AuditDatabaseEnabled bool `json:"auditDatabaseEnabled,omitempty"`
}

// WorkbenchResourceProfileAccess grants a user, a group, or everyone access to a set of Workbench resource profiles.
type WorkbenchResourceProfileAccess struct {
	// Keep the validation markers on Match in sync with validateResourceProfileAccessMatch in the Site controller.
	// This note is a separate comment so it stays out of the CRD description.

	// Match selects who the entry applies to: "*" for everyone, "@group" for members of a (NSS/POSIX) group,
	// or a bare username.
	// A leading "*" is only valid as exactly "*". Whitespace is rejected conservatively: Workbench user provisioning
	// normalizes group names (lowercase, spaces to "_"), so provisioned group names never contain whitespace.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=256
	// +kubebuilder:validation:Pattern=`^(\*|@?[^\s\[\]@*][^\s\[\]]*)$`
	Match string `json:"match"`

	// ResourceProfiles lists the resource profile keys offered to the match. They are written to resource-profiles
	// in this order.
	// +listType=set
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=64
	// +kubebuilder:validation:items:MinLength=1
	ResourceProfiles []string `json:"resourceProfiles"`
}

type InternalChronicleSpec struct {
	// Enabled controls whether Chronicle is running. Defaults to true.
	// Setting to false suspends Chronicle: stops the StatefulSet and removes the service.
	// Re-enabling restores full service.
	// +kubebuilder:default=true
	// +optional
	Enabled *bool `json:"enabled,omitempty"`

	// Teardown permanently destroys all Chronicle resources.
	// Only takes effect when Enabled is false.
	// Re-enabling after teardown starts fresh.
	// +kubebuilder:default=false
	// +optional
	Teardown *bool `json:"teardown,omitempty"`

	NodeSelector map[string]string `json:"nodeSelector,omitempty"`

	// TopologySpreadConstraints steers where the Chronicle server pod is placed across topology
	// domains (for example architectures or zones). Chronicle runs a single replica, so this only
	// affects placement and does not provide high availability. If a constraint omits
	// labelSelector, the operator fills in a selector matching this component's pods. Chronicle
	// runs as a StatefulSet, so matchLabelKeys is not defaulted.
	// To spread several components together, see docs/guides/topology-spread.md.
	// +optional
	// +kubebuilder:validation:XValidation:rule="self.all(c, c.maxSkew >= 1 && c.topologyKey != '')",message="each constraint needs maxSkew >= 1 and a non-empty topologyKey"
	// +kubebuilder:validation:XValidation:rule="self.all(c, !has(c.minDomains) || (c.minDomains >= 1 && c.whenUnsatisfiable == 'DoNotSchedule'))",message="minDomains must be >= 1 and requires whenUnsatisfiable: DoNotSchedule"
	TopologySpreadConstraints []corev1.TopologySpreadConstraint `json:"topologySpreadConstraints,omitempty"`

	// Resources sets the chronicle-server container's resource requests/limits.
	// If unset, product defaults are applied. Setting this replaces the defaults entirely.
	Resources *corev1.ResourceRequirements `json:"resources,omitempty"`

	Image string `json:"image,omitempty"`

	AddEnv map[string]string `json:"addEnv,omitempty"`

	ImagePullPolicy corev1.PullPolicy `json:"imagePullPolicy,omitempty"`

	S3Bucket string `json:"s3Bucket,omitempty"`

	AgentImage string `json:"agentImage,omitempty"`
}

type InternalKeycloakSpec struct {
	Enabled         bool              `json:"enabled,omitempty"`
	Image           string            `json:"image,omitempty"`
	ImagePullPolicy corev1.PullPolicy `json:"imagePullPolicy,omitempty"`
	NodeSelector    map[string]string `json:"nodeSelector,omitempty"`
}

type SnowflakeConfig struct {
	AccountId string `json:"accountId,omitempty"`
	ClientId  string `json:"clientId,omitempty"`
}

type DatabricksConfig struct {
	Name     string `json:"name,omitempty"`
	Url      string `json:"url,omitempty"`
	ClientId string `json:"clientId,omitempty"`
	TenantId string `json:"tenantId,omitempty"`
}

type PositronConfig struct {
	Enabled                      int                              `json:"enabled,omitempty"`
	Exe                          string                           `json:"exe,omitempty"`
	Args                         string                           `json:"args,omitempty"`
	DefaultSessionContainerImage string                           `json:"defaultSessionContainerImage,omitempty"`
	SessionContainerImages       []string                         `json:"sessionContainerImages,omitempty"`
	PositronSessionPath          string                           `json:"positronSessionPath,omitempty"`
	SessionNoProfile             int                              `json:"sessionNoProfile,omitempty"`
	UserDataDir                  string                           `json:"userDataDir,omitempty"`
	AllowFileDownloads           int                              `json:"allowFileDownloads,omitempty"`
	AllowFileUploads             int                              `json:"allowFileUploads,omitempty"`
	SessionTimeoutKillHours      *int                             `json:"sessionTimeoutKillHours,omitempty"`
	Extensions                   []string                         `json:"extensions,omitempty"`
	UserSettings                 map[string]*apiextensionsv1.JSON `json:"userSettings,omitempty"`

	// Version pins a specific Positron Pro version for sessions. When set,
	// team-operator attaches the posit/workbench-positron-init:<version>
	// init container to session pods and the Workbench server pod and
	// points positron.conf `exe` at the delivered binary. When empty,
	// Workbench uses its bundled Positron.
	// Setting Exe explicitly suppresses the auto-derived path.
	// +optional
	Version string `json:"version,omitempty"`
}

type VSCodeConfig struct {
	Enabled int    `json:"enabled,omitempty"`
	Exe     string `json:"exe,omitempty"`
	Args    string `json:"args,omitempty"`

	// SessionTimeoutKillHours is the VS Code session timeout. 0 turns it off. If unset, the Workbench-wide
	// sessionTimeoutKillHours applies. If that is unset too, the default is 1 when another vsCodeConfig field
	// is set, and off when vsCodeConfig is omitted.
	// +optional
	SessionTimeoutKillHours *int `json:"sessionTimeoutKillHours,omitempty"`
}

type ApiSettingsConfig struct {
	WorkbenchApiEnabled           int `json:"workbenchApiEnabled,omitempty"`
	WorkbenchApiAdminEnabled      int `json:"workbenchApiAdminEnabled,omitempty"`
	WorkbenchApiSuperAdminEnabled int `json:"workbenchApiSuperAdminEnabled,omitempty"`
}

// SiteStatus defines the observed state of Site
type SiteStatus struct {
	CommonProductStatus `json:",inline"`

	// ConnectReady indicates whether the Connect child resource is ready.
	// +optional
	ConnectReady bool `json:"connectReady,omitempty"`

	// WorkbenchReady indicates whether the Workbench child resource is ready.
	// +optional
	WorkbenchReady bool `json:"workbenchReady,omitempty"`

	// PackageManagerReady indicates whether the PackageManager child resource is ready.
	// +optional
	PackageManagerReady bool `json:"packageManagerReady,omitempty"`

	// ChronicleReady indicates whether the Chronicle child resource is ready.
	// +optional
	ChronicleReady bool `json:"chronicleReady,omitempty"`

	// FlightdeckReady indicates whether the Flightdeck child resource is ready.
	// +optional
	FlightdeckReady bool `json:"flightdeckReady,omitempty"`
}

//+kubebuilder:object:root=true
//+kubebuilder:subresource:status
//+kubebuilder:printcolumn:name="Ready",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
//+kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"
//+genclient
//+k8s:openapi-gen=true

// Site is the Schema for the sites API
type Site struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   SiteSpec   `json:"spec,omitempty"`
	Status SiteStatus `json:"status,omitempty"`
}

//+kubebuilder:object:root=true
//+kubebuilder:resource:path=sites

// SiteList contains a list of Site
type SiteList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Site `json:"items"`
}

func init() {
	SchemeBuilder.Register(&Site{}, &SiteList{})
}

func (s *Site) GetSecretType() product.SiteSecretType {
	return s.Spec.Secret.Type
}

func (s *Site) OwnerReferencesForChildren() []metav1.OwnerReference {
	return []metav1.OwnerReference{
		{
			APIVersion: s.APIVersion,
			Kind:       s.Kind,
			Name:       s.Name,
			UID:        s.UID,
		},
	}
}

// SelectorLabels are immutable!
func (s *Site) SelectorLabels() map[string]string {
	return map[string]string{
		ManagedByLabelKey:          ManagedByLabelValue,
		KubernetesNameLabelKey:     "site",
		KubernetesInstanceLabelKey: s.Name,
	}
}

func (s *Site) KubernetesLabels() map[string]string {
	return product.LabelMerge(s.SelectorLabels(), map[string]string{
		SiteLabelKey:      s.Name,
		ComponentLabelKey: "site",
	})
}
