// SPDX-License-Identifier: MIT
// Copyright (c) 2023-2026 Posit Software, PBC

// +k8s:openapi-gen=true

package v1beta1

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/posit-dev/team-operator/api/product"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
	v1 "sigs.k8s.io/secrets-store-csi-driver/apis/v1"
)

// DefaultRuntimeImageRepo is the default container image repository for Connect runtime images. It holds the same
// images as docker.io/posit/connect-content. The rstudio/* images (ghcr.io/rstudio/content-pro) stop being published
// at the end of 2026.
const DefaultRuntimeImageRepo = "ghcr.io/posit-dev/connect-content"

// ConnectRuntimeImageSpec defines a runtime image for Connect off-host execution
type ConnectRuntimeImageSpec struct {
	// RVersion is the R version (e.g., "4.5.2")
	// +kubebuilder:validation:MinLength=1
	RVersion string `json:"rVersion"`

	// PyVersion is the Python version (e.g., "3.13.9")
	// +kubebuilder:validation:MinLength=1
	PyVersion string `json:"pyVersion"`

	// OSVersion is the OS version (e.g., "ubuntu2204")
	// +kubebuilder:validation:MinLength=1
	OSVersion string `json:"osVersion"`

	// QuartoVersion is the Quarto version (e.g., "1.8.25")
	// +kubebuilder:validation:MinLength=1
	QuartoVersion string `json:"quartoVersion"`

	// Repo is the container image repository (e.g., "ghcr.io/posit-dev/connect-content").
	// For ghcr.io/posit-dev/connect-content and docker.io/posit/connect-content the tag is
	// "R<rVersion>-python<pyVersion>-<os>" (for example R4.6.2-python3.15.3-ubuntu-24.04) and osVersion
	// "ubuntu2204" is written "ubuntu-22.04". Other repositories keep the older
	// "r<rVersion>-py<pyVersion>-<osVersion>" tag. The old default, ghcr.io/rstudio/content-pro, is read as the new
	// default: R and Python pairs it published move to the closest posit image.
	// +kubebuilder:default="ghcr.io/posit-dev/connect-content"
	// +optional
	Repo string `json:"repo,omitempty"`
}

// ToProductDefinition converts a CRD spec to the internal product type
func (s *ConnectRuntimeImageSpec) ToProductDefinition() product.ConnectRuntimeImageDefinition {
	def, _ := s.ResolveProductDefinition()
	return def
}

// ResolveProductDefinition is ToProductDefinition that also reports whether the legacy runtime mapping
// recognised the R and Python pair (see product.MapLegacyRuntime). It is false only for an Ubuntu 22.04 pair on
// a posit connect-content repository that matches no published image.
func (s *ConnectRuntimeImageSpec) ResolveProductDefinition() (product.ConnectRuntimeImageDefinition, bool) {
	repo := s.Repo
	// The API server stores the CRD default on every object, so an object created before the default changed
	// carries the old default repository. It is going away, so it is read the same as an omitted repo.
	if repo == "" || repo == product.LegacyContentRepo {
		repo = DefaultRuntimeImageRepo
	}
	def := s.toDefinition(repo)
	if product.IsPositContentRepo(repo) {
		// move the pairs the old repository published to their closest posit image
		return product.MapLegacyRuntime(def)
	}
	return def, true
}

// UnrecognisedRuntimeImages lists the additional runtime images ("R<r> Python<py> <os>") whose pair the legacy
// mapping did not recognise and that therefore probably name an image tag that does not exist.
func (c *Connect) UnrecognisedRuntimeImages() []string {
	var out []string
	for _, img := range c.Spec.AdditionalRuntimeImages {
		if _, ok := img.ResolveProductDefinition(); !ok {
			out = append(out, fmt.Sprintf("R%s Python%s %s", img.RVersion, img.PyVersion, img.OSVersion))
		}
	}
	return out
}

func (s *ConnectRuntimeImageSpec) toDefinition(repo string) product.ConnectRuntimeImageDefinition {
	return product.ConnectRuntimeImageDefinition{
		PyVersion:     s.PyVersion,
		RVersion:      s.RVersion,
		OSVersion:     s.OSVersion,
		QuartoVersion: s.QuartoVersion,
		Repo:          repo,
	}
}

// ConnectSpec defines the desired state of Connect
type ConnectSpec struct {
	// Probes configures the startup, readiness and liveness probes of the Connect server container. Each is
	// merged over the operator's default: fields that are set win, the rest keep the default.
	// +optional
	Probes *ProbesSpec `json:"probes,omitempty"`

	License       product.LicenseSpec    `json:"license,omitempty"`
	Config        ConnectConfig          `json:"config,omitempty"`
	SessionConfig *product.SessionConfig `json:"sessionConfig,omitempty"`
	Volume        *product.VolumeSpec    `json:"volume,omitempty"`
	SecretType    product.SiteSecretType `json:"secretType,omitempty"`
	Auth          AuthSpec               `json:"auth,omitempty"`

	Url string `json:"url,omitempty"`

	DatabaseConfig PostgresDatabaseConfig `json:"databaseConfig,omitempty"`

	// IngressClass is the ingress class to be used when creating ingress routes
	IngressClass string `json:"ingressClass,omitempty"`

	// IngressAnnotations is a set of annotations to be applied to all ingress routes
	IngressAnnotations map[string]string `json:"ingressAnnotations,omitempty"`

	// ImagePullSecrets is a set of image pull secrets to use for all image pulls. These names / secrets
	// must already exist in the namespace in question.
	ImagePullSecrets []string `json:"imagePullSecrets,omitempty"`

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

	// AddEnv adds arbitrary environment variables to the container env
	//
	// Deprecated: use envVars instead. If the same variable name is set in both
	// addEnv and envVars, envVars takes precedence: it is rendered after addEnv,
	// and Kubernetes resolves a duplicate env var name to the last occurrence.
	AddEnv map[string]string `json:"addEnv,omitempty"`

	// EnvVars adds environment variables to the container, supporting valueFrom (e.g. secretKeyRef).
	EnvVars []corev1.EnvVar `json:"envVars,omitempty"`

	OffHostExecution bool `json:"offHostExecution,omitempty"`

	// AdditionalRuntimeImages specifies additional runtime images to append to the defaults
	// for Connect off-host execution. These are added after the built-in default images.
	// +optional
	AdditionalRuntimeImages []ConnectRuntimeImageSpec `json:"additionalRuntimeImages,omitempty"`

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

	// Sleep puts the service to sleep... so you can debug a crash looping container / etc. It is an ugly escape hatch,
	// but can also be useful on occasion. When true, it overrides Command/Args with "sleep infinity".
	Sleep bool `json:"sleep,omitempty"`

	// Suspended indicates Connect should not run serving resources (Deployment, Service, Ingress)
	// but should preserve data resources (PVC, database, secrets). Set by the Site controller.
	// +optional
	Suspended *bool `json:"suspended,omitempty"`

	SessionImage string `json:"sessionImage,omitempty"`

	// AwsAccountId is the account Id for this AWS Account. It is used to create EKS-to-IAM annotations
	AwsAccountId string `json:"awsAccountId,omitempty"`

	// ClusterDate is the date id (YYYYmmdd) for the cluster. It is used to create EKS-to-IAM annotations
	ClusterDate string `json:"clusterDate,omitempty"`

	// WorkloadCompoundName is the name for the workload
	WorkloadCompoundName string `json:"workloadCompoundName,omitempty"`

	// ChronicleAgentImage is the image used for the Chronicle Agent
	ChronicleAgentImage string `json:"chronicleImage,omitempty"`

	// AdditionalVolumes represents additional VolumeSpec's that can be defined
	AdditionalVolumes []product.VolumeSpec `json:"additionalVolumes,omitempty"`

	// Secret configures the secret management for this Connect
	Secret SecretConfig `json:"secret,omitempty"`

	// WorkloadSecret configures the managed persistent secret for the entire workload account
	WorkloadSecret SecretConfig `json:"workloadSecret,omitempty"`

	// MainDatabaseCredentialSecret configures the secret used for storing the main database credentials
	MainDatabaseCredentialSecret SecretConfig `json:"mainDatabaseCredentialSecret,omitempty"`

	// RegisterOnFirstLogin controls whether new users are automatically registered
	// when they first log in via OAuth2/OIDC. Only applies when auth type is "oidc".
	RegisterOnFirstLogin *bool `json:"registerOnFirstLogin,omitempty"`

	// Debug sets whether to enable debug settings. This setting overrides specific "Config.Logging" sections globally
	Debug bool `json:"debug,omitempty"`

	Replicas int `json:"replicas,omitempty"`

	// Resources sets the server container's resource requests/limits.
	// If unset, product defaults are applied. Setting this replaces the defaults entirely.
	Resources *corev1.ResourceRequirements `json:"resources,omitempty"`

	// DsnSecret is the name of the secret that contains the DSN to include with all Connect sessions
	DsnSecret string `json:"dsnSecret,omitempty"`

	// ChronicleSidecarProductApiKeyEnabled assumes the api key for this product has been added to a secret and
	// injects the secret as an environment variable to the sidecar. **EXPERIMENTAL**
	ChronicleSidecarProductApiKeyEnabled bool `json:"chronicleSidecarProductApiKeyEnabled,omitempty"`
}

// TODO: Validation should require Volume definition for off-host-execution...

// TODO: if config changes, then we should roll over the deployment!

// ConnectStatus defines the observed state of Connect
type ConnectStatus struct {
	CommonProductStatus `json:",inline"`
	KeySecretRef        corev1.SecretReference `json:"keySecretRef,omitempty"`
	// +optional
	Ready bool `json:"ready"`
}

//+kubebuilder:object:root=true
//+kubebuilder:subresource:status
//+kubebuilder:resource:shortName={con,cons},path=connects
//+kubebuilder:printcolumn:name="Ready",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
//+kubebuilder:printcolumn:name="Version",type="string",JSONPath=".status.version"
//+kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"
//+genclient
//+k8s:openapi-gen=true

// Connect is the Schema for the connects API
type Connect struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ConnectSpec   `json:"spec,omitempty"`
	Status ConnectStatus `json:"status,omitempty"`
}

// ConnectList contains a list of Connect
// +kubebuilder:object:root=true
type ConnectList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Connect `json:"items"`
}

func init() {
	SchemeBuilder.Register(&Connect{}, &ConnectList{})
}

func (c *Connect) ComponentName() string {
	return fmt.Sprintf("%s-connect", c.Name)
}

func (c *Connect) SiteName() string { return c.Name }

func (c *Connect) WorkloadCompoundName() string {
	return c.Spec.WorkloadCompoundName
}

func (c *Connect) GetChronicleUrl() string {
	return fmt.Sprintf("http://%s-chronicle.%s.svc.cluster.local", c.Name, c.Namespace)
}

func (c *Connect) GetChronicleAgentImage() string {
	return c.Spec.ChronicleAgentImage
}

func (c *Connect) KeySecretName() string {
	return fmt.Sprintf("%s-key", c.ComponentName())
}

// SelectorLabels are immutable!
func (c *Connect) SelectorLabels() map[string]string {
	return map[string]string{
		ManagedByLabelKey:          ManagedByLabelValue,
		KubernetesNameLabelKey:     "connect",
		KubernetesInstanceLabelKey: c.ComponentName(),
	}
}

func (c *Connect) KubernetesLabels() map[string]string {
	return product.LabelMerge(c.SelectorLabels(), map[string]string{
		SiteLabelKey:      c.Name,
		ComponentLabelKey: "connect",
	})
}

func (c *Connect) DsnSecret() string {
	return c.Spec.DsnSecret
}

func (c *Connect) SessionConfig() *product.SessionConfig {
	return c.Spec.SessionConfig
}

func (c *Connect) SessionServiceAccountName() string {
	return fmt.Sprintf("%s-session", c.ComponentName())
}

func (c *Connect) GetLicenseSpec() product.LicenseSpec {
	return c.Spec.License
}

func (c *Connect) GetLicenseConstants() product.LicenseConstants {
	return product.LicenseConstants{
		Key:           "RSC_LICENSE",
		FilePathKey:   "RSC_LICENSE_FILE_PATH",
		FilePath:      "/etc/rstudio-connect/license.lic",
		LicenseUrlKey: "RSC_LICENSE_FILE_URL",
	}
}

func (c *Connect) ShortName() string {
	return "pub"
}

func (c *Connect) GetSecretType() product.SiteSecretType {
	return c.Spec.Secret.Type
}

func (c *Connect) GetSecretVaultName() string {
	return c.Spec.Secret.VaultName
}

func (c *Connect) GetClusterDate() string {
	return c.Spec.ClusterDate
}

func (c *Connect) GetAwsAccountId() string {
	return c.Spec.AwsAccountId
}

func (c *Connect) OwnerReferencesForChildren() []metav1.OwnerReference {
	return []metav1.OwnerReference{
		{
			APIVersion: c.APIVersion,
			Kind:       c.Kind,
			Name:       c.Name,
			UID:        c.UID,
		},
	}
}

// DefaultRuntimeYAML lists the default content images: ghcr.io/posit-dev/connect-content tags that exist for
// Ubuntu 22.04 (the tag carries the exact R and Python versions; the Quarto versions are the ones inside).
func (c *Connect) DefaultRuntimeYAML() (string, error) {
	def := product.ConnectRuntimeDefinition{
		Images: []product.RuntimeYAMLImageEntry{},
	}

	for _, img := range []product.ConnectRuntimeImageDefinition{
		{
			PyVersion:     "3.13.12",
			RVersion:      "4.5.2",
			OSVersion:     "ubuntu2204",
			QuartoVersion: "1.8.27",
			Repo:          DefaultRuntimeImageRepo,
		},
		{
			PyVersion:     "3.12.15",
			RVersion:      "4.4.3",
			OSVersion:     "ubuntu2204",
			QuartoVersion: "1.10.18",
			Repo:          DefaultRuntimeImageRepo,
		},
		{
			PyVersion:     "3.11.16",
			RVersion:      "4.2.3",
			OSVersion:     "ubuntu2204",
			QuartoVersion: "1.10.18",
			Repo:          DefaultRuntimeImageRepo,
		},
	} {

		imgEntry, err := img.GenerateImageEntry()
		if err != nil {
			return "", err
		}

		def.Images = append(def.Images, imgEntry)
	}

	// Append any additional runtime images from the spec
	for _, additionalImg := range c.Spec.AdditionalRuntimeImages {
		imgDef := additionalImg.ToProductDefinition()
		imgEntry, err := imgDef.GenerateImageEntry()
		if err != nil {
			return "", err
		}
		def.Images = append(def.Images, imgEntry)
	}

	return def.BuildDefaultRuntimeYAML()
}

func (c *Connect) SecretProviderClassName() string {
	return fmt.Sprintf("%s-secrets", c.ComponentName())
}

func (c *Connect) secretProviderClassVolumeSource() *corev1.VolumeSource {
	return &corev1.VolumeSource{
		CSI: &corev1.CSIVolumeSource{
			Driver:   "secrets-store.csi.k8s.io",
			ReadOnly: ptr.To(true),
			FSType:   nil,
			VolumeAttributes: map[string]string{
				"secretProviderClass": c.SecretProviderClassName(),
			},
			NodePublishSecretRef: nil,
		},
	}
}

func (c *Connect) DataDirVolumeDef() *product.VolumeDef {
	return &product.VolumeDef{
		Source: &corev1.VolumeSource{
			PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{
				ClaimName: c.ComponentName(),
				ReadOnly:  false,
			},
		},
		Mounts: []*product.VolumeMountDef{
			{MountPath: "/var/lib/rstudio-connect"},
		},
	}
}

func (c *Connect) OffHostExecutionVolumeDef() *product.VolumeDef {
	return &product.VolumeDef{
		Source: &corev1.VolumeSource{
			ConfigMap: &corev1.ConfigMapVolumeSource{
				LocalObjectReference: corev1.LocalObjectReference{
					Name: c.TemplateConfigMapName(),
				},
				Items:       nil,
				DefaultMode: ptr.To(product.MustParseOctal("0644")),
			},
		},
		Mounts: []*product.VolumeMountDef{
			{
				MountPath: "/var/lib/rstudio-connect-launcher/Kubernetes/rstudio-library-templates-data.tpl",
				SubPath:   "rstudio-library-templates-data.tpl",
				ReadOnly:  true,
			},
			{
				MountPath: "/var/lib/rstudio-connect-launcher/Kubernetes/job.tpl",
				SubPath:   "job.tpl",
				ReadOnly:  true,
			},
			{
				MountPath: "/var/lib/rstudio-connect-launcher/Kubernetes/service.tpl",
				SubPath:   "service.tpl",
				ReadOnly:  true,
			},
		},
	}
}

func (c *Connect) CreateVolumeFactory(cfg *ConnectConfig) *product.VolumeFactory {
	vols := map[string]*product.VolumeDef{}
	configVolumeMounts := []*product.VolumeMountDef{
		{MountPath: "/etc/rstudio-connect/rstudio-connect.gcfg", SubPath: "rstudio-connect.gcfg", ReadOnly: true},
	}

	// NOTE: cannot create volumes here or we risk creating a circular reference with the Reconciler...
	// TODO: maybe we push this whole factory down into the controller eventually
	for _, v := range c.Spec.AdditionalVolumes {
		vols["addl-"+v.PvcName] = &product.VolumeDef{
			Name: v.PvcName,
			Source: &corev1.VolumeSource{
				PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{
					ClaimName: v.PvcName,
					ReadOnly:  v.ReadOnly,
				},
			},
			Mounts: []*product.VolumeMountDef{
				{MountPath: v.MountPath},
			},
		}
	}
	if c.Spec.OffHostExecution {
		// mount some config files from the "main" configuration
		configVolumeMounts = product.ConcatLists(configVolumeMounts,
			[]*product.VolumeMountDef{
				{MountPath: "/etc/rstudio-connect/runtime.yaml", SubPath: "runtime.yaml", ReadOnly: true},
				{MountPath: "/etc/rstudio-connect/launcher/launcher.kubernetes.profiles.conf", SubPath: "launcher.kubernetes.profiles.conf", ReadOnly: true},
			})

		// also define the template volume
		vols["template-config"] = c.OffHostExecutionVolumeDef()
	}
	vols["config-volume"] = &product.VolumeDef{
		Source: &corev1.VolumeSource{
			ConfigMap: &corev1.ConfigMapVolumeSource{
				LocalObjectReference: corev1.LocalObjectReference{
					Name: c.ComponentName(),
				},
				Items:       nil,
				DefaultMode: nil,
				Optional:    nil,
			},
		},
		Mounts: configVolumeMounts,
	}

	if c.Spec.Volume != nil {
		vols["data-dir-volume"] = c.DataDirVolumeDef()
	}
	return &product.VolumeFactory{
		Vols: vols,
	}
}

func (c *Connect) CreateSecretVolumeFactory(cfg *ConnectConfig) *product.SecretVolumeFactory {
	vols := map[string]*product.VolumeDef{}

	// this will pivot based on the secret type and license type
	vols["license-volume"] = product.LicenseVolumeDefsFromProduct(c)

	csiEntries := map[string]*product.CSIDef{}

	if c.GetSecretType() == product.SiteSecretAws {
		// TODO: where does this key come from...?
		secretName := fmt.Sprintf("%s-secret-key", c.ComponentName())

		vols["key-volume"] = &product.VolumeDef{
			Source: &corev1.VolumeSource{
				Secret: &corev1.SecretVolumeSource{
					SecretName: secretName,
					Items: []corev1.KeyToPath{
						{Key: "secret.key", Path: "secret.key"},
					},
					DefaultMode: ptr.To(product.MustParseOctal("0600")),
				},
			},
			Mounts: []*product.VolumeMountDef{
				{MountPath: "/var/lib/rstudio-connect/db/secret.key", SubPath: "secret.key", ReadOnly: true},
			},
			Env: []corev1.EnvVar{
				// this dummy env var ensures that the secret above gets provisioned by the secret CSI
				{
					Name: "DUMMY_SECRET_KEY",
					ValueFrom: &corev1.EnvVarSource{
						SecretKeyRef: &corev1.SecretKeySelector{
							LocalObjectReference: corev1.LocalObjectReference{Name: secretName},
							Key:                  "secret.key",
						},
					},
				},
			},
		}

		if cfg.Server != nil && cfg.Server.EmailProvider == "SMTP" {
			smtpSecret := fmt.Sprintf("%s-smtp", c.ComponentName())
			vols["smtp-volume"] = &product.VolumeDef{
				Env: []corev1.EnvVar{
					{
						Name: "CONNECT_SMTP_PASSWORD",
						ValueFrom: &corev1.EnvVarSource{
							SecretKeyRef: &corev1.SecretKeySelector{
								LocalObjectReference: corev1.LocalObjectReference{Name: smtpSecret},
								Key:                  "smtp-password",
							},
						},
					},
					{
						Name: "CONNECT_SMTP_USER",
						ValueFrom: &corev1.EnvVarSource{
							SecretKeyRef: &corev1.SecretKeySelector{
								LocalObjectReference: corev1.LocalObjectReference{Name: smtpSecret},
								Key:                  "smtp-user",
							},
						},
					},
					{
						Name: "CONNECT_SMTP_HOST",
						ValueFrom: &corev1.EnvVarSource{
							SecretKeyRef: &corev1.SecretKeySelector{
								LocalObjectReference: corev1.LocalObjectReference{Name: smtpSecret},
								Key:                  "smtp-host",
							},
						},
					},
					{
						Name: "CONNECT_SMTP_PORT",
						ValueFrom: &corev1.EnvVarSource{
							SecretKeyRef: &corev1.SecretKeySelector{
								LocalObjectReference: corev1.LocalObjectReference{Name: smtpSecret},
								Key:                  "smtp-port",
							},
						},
					},
				},
			}

			// NOTE: the csiEntry/ies are added below...
		}

		dbSecretName := fmt.Sprintf("%s-db", c.ComponentName())
		vols["db-volume"] = &product.VolumeDef{
			Env: []corev1.EnvVar{
				{
					Name: "CONNECT_POSTGRES_PASSWORD",
					ValueFrom: &corev1.EnvVarSource{
						SecretKeyRef: &corev1.SecretKeySelector{
							LocalObjectReference: corev1.LocalObjectReference{Name: dbSecretName},
							Key:                  "password",
						},
					},
				},
				{
					Name: "CONNECT_POSTGRES_INSTRUMENTATIONPASSWORD",
					ValueFrom: &corev1.EnvVarSource{
						SecretKeyRef: &corev1.SecretKeySelector{
							LocalObjectReference: corev1.LocalObjectReference{Name: dbSecretName},
							Key:                  "password",
						},
					},
				},
			},
		}

		if c.Spec.Auth.Type == AuthTypeOidc {
			vols["client-secret-volume"] = &product.VolumeDef{
				Source: c.secretProviderClassVolumeSource(),
				Mounts: []*product.VolumeMountDef{
					{MountPath: "/etc/rstudio-connect/client-secret", SubPath: "client-secret", ReadOnly: true},
				},
			}
		}

		// TODO: an easier way to provision this...?
		//  how to know if "required"...? Are we saying it is required by putting it here?
		csiEntries["secret-csi-volume"] = &product.CSIDef{
			Driver:   "secrets-store.csi.k8s.io",
			ReadOnly: ptr.To(true),
			VolumeAttributes: map[string]string{
				"secretProviderClass": c.SecretProviderClassName(),
			},
		}

	} else if c.GetSecretType() == product.SiteSecretKubernetes {
		vols["key-volume"] = &product.VolumeDef{
			Source: &corev1.VolumeSource{
				Secret: &corev1.SecretVolumeSource{
					// TODO: do we need a default value here?
					SecretName: c.Spec.Secret.VaultName,
					Items: []corev1.KeyToPath{
						{Key: "pub-secret-key", Path: "secret.key"},
					},
					DefaultMode: ptr.To(product.MustParseOctal("0600")),
				},
			},
			Mounts: []*product.VolumeMountDef{
				{MountPath: "/var/lib/rstudio-connect/db/secret.key", SubPath: "secret.key", ReadOnly: true},
			},
		}

		vols["db-volume"] = &product.VolumeDef{
			Env: []corev1.EnvVar{
				{
					Name: "CONNECT_POSTGRES_PASSWORD",
					ValueFrom: &corev1.EnvVarSource{
						SecretKeyRef: &corev1.SecretKeySelector{
							// TODO: do we need a default value here?
							LocalObjectReference: corev1.LocalObjectReference{Name: c.Spec.Secret.VaultName},
							Key:                  "pub-db-password",
						},
					},
				},
				{
					Name: "CONNECT_POSTGRES_INSTRUMENTATIONPASSWORD",
					ValueFrom: &corev1.EnvVarSource{
						SecretKeyRef: &corev1.SecretKeySelector{
							// TODO: do we need a default value here?
							LocalObjectReference: corev1.LocalObjectReference{Name: c.Spec.Secret.VaultName},
							Key:                  "pub-db-password",
						},
					},
				},
			},
		}

		if cfg.Server != nil && cfg.Server.EmailProvider == "SMTP" {
			vols["smtp-volume"] = &product.VolumeDef{
				Env: []corev1.EnvVar{
					{
						Name: "CONNECT_SMTP_PASSWORD",
						ValueFrom: &corev1.EnvVarSource{
							SecretKeyRef: &corev1.SecretKeySelector{
								LocalObjectReference: corev1.LocalObjectReference{Name: c.Spec.Secret.VaultName},
								Key:                  "pub-smtp-password",
							},
						},
					},
					{
						Name: "CONNECT_SMTP_USER",
						ValueFrom: &corev1.EnvVarSource{
							SecretKeyRef: &corev1.SecretKeySelector{
								LocalObjectReference: corev1.LocalObjectReference{Name: c.Spec.Secret.VaultName},
								Key:                  "pub-smtp-user",
							},
						},
					},
					{
						Name: "CONNECT_SMTP_HOST",
						ValueFrom: &corev1.EnvVarSource{
							SecretKeyRef: &corev1.SecretKeySelector{
								LocalObjectReference: corev1.LocalObjectReference{Name: c.Spec.Secret.VaultName},
								Key:                  "pub-smtp-host",
							},
						},
					},
					{
						Name: "CONNECT_SMTP_PORT",
						ValueFrom: &corev1.EnvVarSource{
							SecretKeyRef: &corev1.SecretKeySelector{
								LocalObjectReference: corev1.LocalObjectReference{Name: c.Spec.Secret.VaultName},
								Key:                  "pub-smtp-port",
							},
						},
					},
				},
			}
		}

		if c.Spec.Auth.Type == AuthTypeOidc {
			vols["client-secret-volume"] = &product.VolumeDef{
				Source: &corev1.VolumeSource{
					Secret: &corev1.SecretVolumeSource{
						SecretName: c.GetSecretVaultName(),
						Items: []corev1.KeyToPath{
							{
								Key:  "pub-client-secret",
								Path: "client-secret",
							},
						},
					},
				},
				Mounts: []*product.VolumeMountDef{
					{MountPath: "/etc/rstudio-connect/client-secret", SubPath: "client-secret", ReadOnly: true},
				},
			}
		}
	} else {
		// uh oh... some other type of secret...?
	}

	return &product.SecretVolumeFactory{
		Vols:       vols,
		Env:        nil,
		CsiEntries: csiEntries,
	}
}

func (c *Connect) ConfigVolume() []corev1.Volume {
	vols := []corev1.Volume{
		{
			Name: "config-volume",
			VolumeSource: corev1.VolumeSource{
				ConfigMap: &corev1.ConfigMapVolumeSource{
					LocalObjectReference: corev1.LocalObjectReference{
						Name: c.ComponentName(),
					},
					Items:       nil,
					DefaultMode: nil,
					Optional:    nil,
				},
			},
		},
	}
	if c.GetSecretType() == product.SiteSecretKubernetes {
		vols = append(vols,
			corev1.Volume{
				Name: "key-volume",
				VolumeSource: corev1.VolumeSource{
					Secret: &corev1.SecretVolumeSource{
						SecretName: c.Spec.Secret.VaultName,
						Items: []corev1.KeyToPath{
							{Key: "pub-secret-key", Path: "secret.key"},
						},
						DefaultMode: ptr.To(product.MustParseOctal("0600")),
					},
				},
			},
		)
	} else if c.GetSecretType() == product.SiteSecretAws {
		vols = append(vols,
			corev1.Volume{
				Name: "key-volume",
				VolumeSource: corev1.VolumeSource{
					Secret: &corev1.SecretVolumeSource{
						SecretName: fmt.Sprintf("%s-secret-key", c.ComponentName()),
						Items: []corev1.KeyToPath{
							{Key: "secret.key", Path: "secret.key"},
						},
						DefaultMode: ptr.To(product.MustParseOctal("0600")),
					},
				},
			},
		)
	} else {
		// uh oh... this is an unhandled case / secret type!
	}
	return vols
}

func (c *Connect) TokenVolumeMounts() []corev1.VolumeMount {
	return []corev1.VolumeMount{
		{
			Name:      "kube-api-access-volume",
			ReadOnly:  true,
			MountPath: "/var/run/secrets/kubernetes.io/serviceaccount",
		},
	}
}

func (c *Connect) TokenVolumes() []corev1.Volume {
	return []corev1.Volume{
		{
			Name: "kube-api-access-volume",
			VolumeSource: corev1.VolumeSource{
				Projected: &corev1.ProjectedVolumeSource{
					Sources: []corev1.VolumeProjection{
						{
							ServiceAccountToken: &corev1.ServiceAccountTokenProjection{
								ExpirationSeconds: ptr.To(int64(3600)),
								Path:              "token",
							},
						},
						{
							ConfigMap: &corev1.ConfigMapProjection{
								LocalObjectReference: corev1.LocalObjectReference{
									Name: "kube-root-ca.crt",
								},
								Items: []corev1.KeyToPath{
									{
										Key:  "ca.crt",
										Path: "ca.crt",
									},
								},
							},
						},
						{
							DownwardAPI: &corev1.DownwardAPIProjection{
								Items: []corev1.DownwardAPIVolumeFile{
									{
										Path: "namespace",
										FieldRef: &corev1.ObjectFieldSelector{
											APIVersion: "v1",
											FieldPath:  "metadata.namespace",
										},
									},
								},
							},
						},
					},
					DefaultMode: ptr.To(product.MustParseOctal("0644")),
				},
			},
		},
	}
}

func (c *Connect) TemplateConfigMapName() string {
	return fmt.Sprintf("%s-templates", c.ComponentName())
}

func (c *Connect) defaultSessionLabels() map[string]string {
	return map[string]string{
		SiteLabelKey:      c.Name,
		ComponentLabelKey: "connect-session",
	}
}

func (c *Connect) createDefaultSessionConfig(vf *product.MultiContainerVolumeFactory) *product.SessionConfig {
	// IMPORTANT NOTE: if you change defaults here... they may not always be applied.
	//   The defaults are "merged" in manually in the SessionConfigTemplateData method below
	return &product.SessionConfig{
		Service: &product.ServiceConfig{
			Type:   "ClusterIP",
			Labels: c.defaultSessionLabels(),
		},
		Pod: &product.PodConfig{
			Annotations:        nil,
			Labels:             c.defaultSessionLabels(),
			ServiceAccountName: c.SessionServiceAccountName(),
			Volumes: product.ConcatLists(
				[]corev1.Volume{},
				vf.Volumes(),
			),
			VolumeMounts: product.ConcatLists(
				[]corev1.VolumeMount{},
				vf.VolumeMounts(),
			),
			Env:              vf.EnvVars(),
			ImagePullPolicy:  "",
			ImagePullSecrets: nil,
			InitContainers: product.ConcatLists(
				[]corev1.Container{},
				vf.InitContainers(),
			),
			ExtraContainers:          nil,
			ContainerSecurityContext: corev1.SecurityContext{},
			DefaultSecurityContext:   corev1.SecurityContext{},
			SecurityContext:          corev1.SecurityContext{},
			Tolerations:              nil,
			Affinity:                 nil,
			NodeSelector:             nil,
			PriorityClassName:        "",
			Command:                  nil,
		},
		Job: &product.JobConfig{
			Labels: c.defaultSessionLabels(),
		},
	}
}

func (c *Connect) SiteSessionSecretProviderClass(ctx context.Context) (*v1.SecretProviderClass, error) {
	return product.SiteSessionSecretProviderClass(ctx, c)
}

func (c *Connect) SessionConfigTemplateData(ctx context.Context) string {
	l := product.LoggerFromContext(ctx)
	// TODO: we could also probably combine this method with the Workbench analog

	vFactory := c.CreateSessionVolumeFactory(ctx)
	defaultSessionConfig := c.createDefaultSessionConfig(vFactory)

	sess := &product.SessionConfig{}
	if c.Spec.SessionConfig != nil {
		sess = c.Spec.SessionConfig

		// merge in the defaults manually

		// Service Type
		if sess.Service == nil {
			sess.Service = defaultSessionConfig.Service
		} else {
			if sess.Service.Type == "" {
				sess.Service.Type = defaultSessionConfig.Service.Type
			}
			sess.Service.Labels = product.LabelMerge(sess.Service.Labels, defaultSessionConfig.Service.Labels)
		}

		// Pod Volumes
		if sess.Pod == nil {
			sess.Pod = defaultSessionConfig.Pod
		} else {
			// fill in volumes
			// TODO: yes there can be a naming conflict... we are ignoring that possibility
			sess.Pod.Volumes = product.ConcatLists(
				sess.Pod.Volumes,
				defaultSessionConfig.Pod.Volumes,
			)
			sess.Pod.VolumeMounts = product.ConcatLists(
				sess.Pod.VolumeMounts,
				defaultSessionConfig.Pod.VolumeMounts,
			)

			// and init containers
			sess.Pod.InitContainers = product.ConcatLists(
				sess.Pod.InitContainers,
				defaultSessionConfig.Pod.InitContainers,
			)
			// and labels
			sess.Pod.Labels = product.LabelMerge(sess.Pod.Labels, defaultSessionConfig.Pod.Labels)
		}

		// Job Config (empty)
		if sess.Job == nil {
			sess.Job = defaultSessionConfig.Job
		} else {
			// fill in labels
			sess.Job.Labels = product.LabelMerge(sess.Job.Labels, defaultSessionConfig.Job.Labels)
		}

	} else {
		// use the default
		sess = defaultSessionConfig
	}

	if str, err := sess.GenerateSessionConfigTemplate(); err != nil {
		l.Error(err, "Error generating session config template")
		return ""
	} else {
		return str
	}
}

func (c *Connect) CreateSessionVolumeFactory(ctx context.Context) *product.MultiContainerVolumeFactory {
	img := c.Spec.SessionImage
	if img == "" {
		// set a default for now...
		// TODO: make this better!! determine version from somewhere?
		img = DefaultContentInitImage(c.Spec.Image)
	}

	mcv := &product.MultiContainerVolumeFactory{
		SecretVolumeFactory: product.SecretVolumeFactory{
			Vols:                 map[string]*product.VolumeDef{},
			Env:                  []corev1.EnvVar{},
			CsiEntries:           map[string]*product.CSIDef{},
			CsiAllSecrets:        map[string]string{},
			CsiKubernetesSecrets: map[string]map[string]string{},
		},
		InitContainerDefs: map[string]*product.ContainerDef{
			"init-runtime": {
				Image: img,
				// PullIfNotPresent: tag is pinned to Connect version, so a cached copy is always correct.
				ImagePullPolicy: corev1.PullIfNotPresent,
				Mounts: map[string]*product.VolumeMountDef{
					"init-volume": {
						MountPath: "/mnt/rstudio-connect-runtime",
						ReadOnly:  false,
					},
				},
				SecurityContext: &corev1.SecurityContext{},
			},
		},
	}

	mcv.Vols["init-volume"] = &product.VolumeDef{
		Source: &corev1.VolumeSource{
			EmptyDir: &corev1.EmptyDirVolumeSource{},
		},
		Mounts: []*product.VolumeMountDef{
			{MountPath: "/opt/rstudio-connect/"},
		},
	}

	// NOTE: this is copied wholesale from the ConnectVolumeFactory... we should refactor this...
	// TODO: find a way to consolidate this duplication with the ConnectVolumeFactory
	for _, v := range c.Spec.AdditionalVolumes {
		mcv.Vols["addl-"+v.PvcName] = &product.VolumeDef{
			Name: v.PvcName,
			Source: &corev1.VolumeSource{
				PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{
					ClaimName: v.PvcName,
					ReadOnly:  v.ReadOnly,
				},
			},
			Mounts: []*product.VolumeMountDef{
				{MountPath: v.MountPath},
			},
		}
	}

	product.ParseSessionEnvVarSecrets(ctx, c, mcv)
	product.ConfigureDsn(c, mcv)

	return mcv
}

// contentInitRepo is the repository of the Connect content init image.
const contentInitRepo = "ghcr.io/posit-dev/connect-content-init"

// fallbackContentInitTag is used when the Connect image tag does not say which version it is. Pinning it is
// acceptable because it only applies to an image tag with no version in it (for example "ubuntu-24.04"); every
// tag that carries a version gets the matching init image. Move it with Connect releases.
const fallbackContentInitTag = "2026.11.1"

var (
	// new style Connect tags: 2026.12.0-ubuntu-24.04 (the content init image uses the same tag)
	newConnectTag = regexp.MustCompile(`^\d{4}\.\d+\.\d+(-ubuntu-\d+\.\d+)?(-(std|min|pro))?$`)
	// old style Connect tags: ubuntu2204-2024.06.0
	oldConnectTag = regexp.MustCompile(`^ubuntu(\d\d)(\d\d)-(\d{4}\.\d+\.\d+)$`)
)

// DefaultContentInitImage picks the content init image for a Connect image. The init image has to match the
// Connect version, so the version in the Connect tag is reused. It is published under the plain version tag for
// every release (an "-ubuntu-22.04" form exists only for some), so that is the tag used:
// posit/connect:2026.12.0-ubuntu-24.04 and rstudio-connect:ubuntu2204-2024.06.0 give
// posit/connect-content-init:2026.12.0 and :2024.06.0. Without a recognisable tag a pinned fallback is used.
func DefaultContentInitImage(connectImage string) string {
	tag := imageTag(connectImage)
	switch {
	case newConnectTag.MatchString(tag):
		return contentInitRepo + ":" + strings.SplitN(tag, "-", 2)[0]
	case oldConnectTag.MatchString(tag):
		return contentInitRepo + ":" + oldConnectTag.FindStringSubmatch(tag)[3]
	}
	return contentInitRepo + ":" + fallbackContentInitTag
}

// imageTag returns the tag of an image reference, without any digest ("" when there is none).
func imageTag(image string) string {
	if i := strings.LastIndex(image, "@"); i != -1 {
		image = image[:i]
	}
	name := image[strings.LastIndex(image, "/")+1:]
	if i := strings.LastIndex(name, ":"); i != -1 {
		return name[i+1:]
	}
	return ""
}
