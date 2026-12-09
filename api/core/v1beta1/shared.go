package v1beta1

import (
	"slices"

	"github.com/posit-dev/team-operator/api/product"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type VolumeSourceType string

const (
	VolumeSourceTypeNone        VolumeSourceType = ""
	VolumeSourceTypeFsxZfs      VolumeSourceType = "fsx-zfs"
	VolumeSourceTypeNfs         VolumeSourceType = "nfs"
	VolumeSourceTypeAzureNetApp VolumeSourceType = "azure-netapp"
)

type StorageClass string

const (
	StorageClassAzureNetApp StorageClass = "azure-netapp-files"
)

type VolumeSource struct {
	Type     VolumeSourceType `json:"type,omitempty"`
	VolumeId string           `json:"volumeId,omitempty"`
	DnsName  string           `json:"dnsName,omitempty"`
}

type AuthType string

const (
	AuthTypePassword     AuthType     = "password"
	AuthTypeOidc         AuthType     = "oidc"
	AuthTypeSaml         AuthType     = "saml"
	NetworkTrustFull     NetworkTrust = 100
	NetworkTrustSameSite NetworkTrust = 50
	NetworkTrustZero     NetworkTrust = 0
)

type NetworkTrust uint8

type AuthSpec struct {
	Type               AuthType `json:"type,omitempty"`
	ClientId           string   `json:"clientId,omitempty"`
	Issuer             string   `json:"issuer,omitempty"`
	Groups             bool     `json:"groups,omitempty"`
	UsernameClaim      string   `json:"usernameClaim,omitempty"`
	EmailClaim         string   `json:"emailClaim,omitempty"`
	UniqueIdClaim      string   `json:"uniqueIdClaim,omitempty"`
	GroupsClaim        string   `json:"groupsClaim,omitempty"`
	DisableGroupsClaim bool     `json:"disableGroupsClaim,omitempty"`
	SamlMetadataUrl    string   `json:"samlMetadataUrl,omitempty"`
	// SAML-specific attribute mappings (mutually exclusive with SamlIdPAttributeProfile)
	SamlIdPAttributeProfile  string   `json:"samlIdPAttributeProfile,omitempty"`
	SamlUsernameAttribute    string   `json:"samlUsernameAttribute,omitempty"`
	SamlFirstNameAttribute   string   `json:"samlFirstNameAttribute,omitempty"`
	SamlLastNameAttribute    string   `json:"samlLastNameAttribute,omitempty"`
	SamlEmailAttribute       string   `json:"samlEmailAttribute,omitempty"`
	Scopes                   []string `json:"scopes,omitempty"`
	ViewerRoleMapping        []string `json:"viewerRoleMapping,omitempty"`
	PublisherRoleMapping     []string `json:"publisherRoleMapping,omitempty"`
	AdministratorRoleMapping []string `json:"administratorRoleMapping,omitempty"`
}

type SecretConfig struct {
	VaultName string                 `json:"vaultName,omitempty"`
	Type      product.SiteSecretType `json:"type,omitempty"`
}

// componentSelector is the label-identity selector for a component's own pods —
// shared by anti-affinity and topology spread so both target the same pod set.
func componentSelector(p product.KubernetesLabelser) *metav1.LabelSelector {
	return &metav1.LabelSelector{
		MatchExpressions: []metav1.LabelSelectorRequirement{
			{
				Key:      KubernetesInstanceLabelKey,
				Operator: metav1.LabelSelectorOpIn,
				Values: []string{
					p.KubernetesLabels()[KubernetesInstanceLabelKey],
				},
			},
			{
				Key:      SiteLabelKey,
				Operator: metav1.LabelSelectorOpIn,
				Values: []string{
					p.KubernetesLabels()[SiteLabelKey],
				},
			},
		},
	}
}

// ComponentSpecPodAntiAffinity generates a *corev1.PodAntiAffinity suitable for use in a
// given component's deployment template spec to inform kubernetes to place pod replicas
// on separate nodes when possible.
func ComponentSpecPodAntiAffinity(p product.KubernetesLabelser, namespace string) *corev1.PodAntiAffinity {
	return &corev1.PodAntiAffinity{
		PreferredDuringSchedulingIgnoredDuringExecution: []corev1.WeightedPodAffinityTerm{
			{
				Weight: 1,
				PodAffinityTerm: corev1.PodAffinityTerm{
					TopologyKey:   "kubernetes.io/hostname",
					Namespaces:    []string{namespace},
					LabelSelector: componentSelector(p),
				},
			},
		},
	}
}

// podTemplateHashLabelKey is the label the Deployment controller adds to every ReplicaSet's pods.
const podTemplateHashLabelKey = "pod-template-hash"

// ComponentSpecTopologySpreadConstraints returns a deep copy of constraints prepared for a
// component's pod template. It returns nil for empty input so unset configuration renders no
// constraints.
//
// A constraint with a nil LabelSelector gets componentSelector (the same instance and site
// labels the pod anti-affinity uses), leaving out any key already in MatchLabelKeys since the
// API server rejects a key in both. The instance key is the exception: it always stays in the
// selector and is removed from MatchLabelKeys instead, so clusters that drop matchLabelKeys
// still count only this component's pods. A nil LabelSelector matches zero pods (Kubernetes
// semantics: metav1.LabelSelectorAsSelector(nil) returns labels.Nothing()), silently turning
// maxSkew/whenUnsatisfiable into a no-op, so this default exists to make the common case
// (spread this component's own replicas) work without the caller re-deriving labels the
// operator already owns.
//
// When isDeployment is true, "pod-template-hash" is added to MatchLabelKeys so pods of old
// ReplicaSets are not counted during a rollout. When the operator fills in the selector it is
// always added; with a user-provided selector it is added only when MatchLabelKeys is empty
// and the selector does not already constrain that key, because the API server rejects the
// overlap. Explicit user-provided selectors are never modified, though the added key narrows
// what they count.
func ComponentSpecTopologySpreadConstraints(
	constraints []corev1.TopologySpreadConstraint,
	p product.KubernetesLabelser,
	isDeployment bool,
) []corev1.TopologySpreadConstraint {
	if len(constraints) == 0 {
		return nil
	}
	out := make([]corev1.TopologySpreadConstraint, 0, len(constraints))
	for i := range constraints {
		c := *constraints[i].DeepCopy()
		if c.LabelSelector == nil {
			// Clusters without MatchLabelKeysInPodTopologySpread drop matchLabelKeys, so the
			// instance key stays in the selector instead (equivalent narrowing).
			c.MatchLabelKeys = slices.DeleteFunc(c.MatchLabelKeys, func(k string) bool {
				return k == KubernetesInstanceLabelKey
			})
			if len(c.MatchLabelKeys) == 0 {
				c.MatchLabelKeys = nil
			}
			sel := componentSelector(p)
			sel.MatchExpressions = slices.DeleteFunc(sel.MatchExpressions, func(r metav1.LabelSelectorRequirement) bool {
				return slices.Contains(c.MatchLabelKeys, r.Key)
			})
			c.LabelSelector = sel
			if isDeployment && !slices.Contains(c.MatchLabelKeys, podTemplateHashLabelKey) {
				c.MatchLabelKeys = append(c.MatchLabelKeys, podTemplateHashLabelKey)
			}
		} else if isDeployment && len(c.MatchLabelKeys) == 0 && !selectorUsesKey(c.LabelSelector, podTemplateHashLabelKey) {
			c.MatchLabelKeys = []string{podTemplateHashLabelKey}
		}
		out = append(out, c)
	}
	return out
}

func selectorUsesKey(sel *metav1.LabelSelector, key string) bool {
	if _, ok := sel.MatchLabels[key]; ok {
		return true
	}
	for _, e := range sel.MatchExpressions {
		if e.Key == key {
			return true
		}
	}
	return false
}
