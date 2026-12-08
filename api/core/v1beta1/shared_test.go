package v1beta1_test

import (
	"testing"

	"github.com/posit-dev/team-operator/api/core/v1beta1"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type fakeKubernetesLabeler struct{}

func (fkl *fakeKubernetesLabeler) KubernetesLabels() map[string]string {
	return map[string]string{
		v1beta1.KubernetesInstanceLabelKey: "fiona",
		v1beta1.SiteLabelKey:               "tfs",
	}
}

func (fkl *fakeKubernetesLabeler) SelectorLabels() map[string]string {
	return map[string]string{
		v1beta1.ManagedByLabelKey:      v1beta1.ManagedByLabelValue,
		v1beta1.KubernetesNameLabelKey: "fakey-mc-fakerson",
	}
}

func TestComponentSpecPodAntiAffinity(t *testing.T) {
	r := require.New(t)

	cpaa := v1beta1.ComponentSpecPodAntiAffinity(&fakeKubernetesLabeler{}, "larping")

	r.Len(cpaa.PreferredDuringSchedulingIgnoredDuringExecution, 1)

	wpat0 := cpaa.PreferredDuringSchedulingIgnoredDuringExecution[0]

	r.Equal(int32(1), wpat0.Weight)
	r.Equal("kubernetes.io/hostname", wpat0.PodAffinityTerm.TopologyKey)
	r.Equal([]string{"larping"}, wpat0.PodAffinityTerm.Namespaces)

	melsKeys := []string{}

	for _, lsr := range wpat0.PodAffinityTerm.LabelSelector.MatchExpressions {
		melsKeys = append(melsKeys, lsr.Key)
	}

	r.Contains(melsKeys, v1beta1.KubernetesInstanceLabelKey)
	r.Contains(melsKeys, v1beta1.SiteLabelKey)
}

func fakeLabeler() *fakeKubernetesLabeler { return &fakeKubernetesLabeler{} }

func TestComponentSpecTopologySpreadConstraints_EmptyIsNil(t *testing.T) {
	r := require.New(t)
	r.Nil(v1beta1.ComponentSpecTopologySpreadConstraints(nil, fakeLabeler(), true))
	r.Nil(v1beta1.ComponentSpecTopologySpreadConstraints([]corev1.TopologySpreadConstraint{}, fakeLabeler(), true))
}

func TestComponentSpecTopologySpreadConstraints_FillsNilSelector(t *testing.T) {
	r := require.New(t)
	in := []corev1.TopologySpreadConstraint{{MaxSkew: 1, TopologyKey: "kubernetes.io/arch", WhenUnsatisfiable: corev1.DoNotSchedule}}

	out := v1beta1.ComponentSpecTopologySpreadConstraints(in, fakeLabeler(), true)

	r.Len(out, 1)
	r.Equal(int32(1), out[0].MaxSkew)
	r.Equal("kubernetes.io/arch", out[0].TopologyKey)
	r.Equal([]metav1.LabelSelectorRequirement{
		{Key: "app.kubernetes.io/instance", Operator: metav1.LabelSelectorOpIn, Values: []string{"fiona"}},
		{Key: "posit.team/site", Operator: metav1.LabelSelectorOpIn, Values: []string{"tfs"}},
	}, out[0].LabelSelector.MatchExpressions)
}

func TestComponentSpecTopologySpreadConstraints_KeepsUserSelectorAndKeys(t *testing.T) {
	r := require.New(t)
	sel := &metav1.LabelSelector{MatchLabels: map[string]string{"mine": "yes"}}
	in := []corev1.TopologySpreadConstraint{{
		MaxSkew: 1, TopologyKey: "topology.kubernetes.io/zone", WhenUnsatisfiable: corev1.ScheduleAnyway,
		LabelSelector: sel, MatchLabelKeys: []string{"custom-key"},
	}}

	out := v1beta1.ComponentSpecTopologySpreadConstraints(in, fakeLabeler(), true)

	r.Equal(map[string]string{"mine": "yes"}, out[0].LabelSelector.MatchLabels)
	r.Empty(out[0].LabelSelector.MatchExpressions)
	r.Equal([]string{"custom-key"}, out[0].MatchLabelKeys)
}

// Mirrors the "spread several components together" recipe in docs/guides/topology-spread.md.
func TestComponentSpecTopologySpreadConstraints_MultiComponentRecipe(t *testing.T) {
	r := require.New(t)
	in := []corev1.TopologySpreadConstraint{{
		MaxSkew: 1, TopologyKey: "topology.kubernetes.io/zone", WhenUnsatisfiable: corev1.ScheduleAnyway,
		LabelSelector: &metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{{
			Key: "app.kubernetes.io/instance", Operator: metav1.LabelSelectorOpIn, Values: []string{"main-connect", "main-workbench"},
		}}},
		MatchLabelKeys: []string{"posit.team/site"},
	}}

	out := v1beta1.ComponentSpecTopologySpreadConstraints(in, fakeLabeler(), true)

	r.Equal(in, out)
}

func TestComponentSpecTopologySpreadConstraints_MatchLabelKeysOnlyForDeployments(t *testing.T) {
	r := require.New(t)
	in := []corev1.TopologySpreadConstraint{{MaxSkew: 1, TopologyKey: "kubernetes.io/arch", WhenUnsatisfiable: corev1.DoNotSchedule}}

	r.Equal([]string{"pod-template-hash"}, v1beta1.ComponentSpecTopologySpreadConstraints(in, fakeLabeler(), true)[0].MatchLabelKeys)
	r.Nil(v1beta1.ComponentSpecTopologySpreadConstraints(in, fakeLabeler(), false)[0].MatchLabelKeys)

	// A nil selector with a user-listed non-component key keeps the full selector; Deployments
	// get pod-template-hash appended.
	in[0].MatchLabelKeys = []string{"custom-key"}
	full := []metav1.LabelSelectorRequirement{
		{Key: "app.kubernetes.io/instance", Operator: metav1.LabelSelectorOpIn, Values: []string{"fiona"}},
		{Key: "posit.team/site", Operator: metav1.LabelSelectorOpIn, Values: []string{"tfs"}},
	}
	out := v1beta1.ComponentSpecTopologySpreadConstraints(in, fakeLabeler(), true)
	r.Equal([]string{"custom-key", "pod-template-hash"}, out[0].MatchLabelKeys)
	r.Equal(full, out[0].LabelSelector.MatchExpressions)
	out = v1beta1.ComponentSpecTopologySpreadConstraints(in, fakeLabeler(), false)
	r.Equal([]string{"custom-key"}, out[0].MatchLabelKeys)
	r.Equal(full, out[0].LabelSelector.MatchExpressions)
	r.Equal([]string{"custom-key"}, in[0].MatchLabelKeys)
}

func TestComponentSpecTopologySpreadConstraints_SkipsHashWhenSelectorUsesIt(t *testing.T) {
	r := require.New(t)
	byLabels := []corev1.TopologySpreadConstraint{{
		TopologyKey: "kubernetes.io/arch", LabelSelector: &metav1.LabelSelector{MatchLabels: map[string]string{"pod-template-hash": "abc"}},
	}}
	byExpr := []corev1.TopologySpreadConstraint{{
		TopologyKey: "kubernetes.io/arch", LabelSelector: &metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{
			{Key: "pod-template-hash", Operator: metav1.LabelSelectorOpExists},
		}},
	}}

	r.Nil(v1beta1.ComponentSpecTopologySpreadConstraints(byLabels, fakeLabeler(), true)[0].MatchLabelKeys)
	r.Nil(v1beta1.ComponentSpecTopologySpreadConstraints(byExpr, fakeLabeler(), true)[0].MatchLabelKeys)
}

func TestComponentSpecTopologySpreadConstraints_FilledSelectorOmitsMatchLabelKeys(t *testing.T) {
	r := require.New(t)
	in := []corev1.TopologySpreadConstraint{{
		TopologyKey: "kubernetes.io/arch", MatchLabelKeys: []string{"posit.team/site"},
	}}

	out := v1beta1.ComponentSpecTopologySpreadConstraints(in, fakeLabeler(), true)

	r.Equal([]metav1.LabelSelectorRequirement{
		{Key: "app.kubernetes.io/instance", Operator: metav1.LabelSelectorOpIn, Values: []string{"fiona"}},
	}, out[0].LabelSelector.MatchExpressions)
	r.Equal([]string{"posit.team/site", "pod-template-hash"}, out[0].MatchLabelKeys)

	// Listing both keys must not yield an empty (match-everything) selector: the instance key
	// moves from matchLabelKeys into the selector.
	in[0].MatchLabelKeys = []string{"app.kubernetes.io/instance", "posit.team/site"}
	for _, isDeployment := range []bool{false, true} {
		out = v1beta1.ComponentSpecTopologySpreadConstraints(in, fakeLabeler(), isDeployment)
		r.Equal([]metav1.LabelSelectorRequirement{
			{Key: "app.kubernetes.io/instance", Operator: metav1.LabelSelectorOpIn, Values: []string{"fiona"}},
		}, out[0].LabelSelector.MatchExpressions)
		want := []string{"posit.team/site"}
		if isDeployment {
			want = append(want, "pod-template-hash")
		}
		r.Equal(want, out[0].MatchLabelKeys)
	}
	r.Equal([]string{"app.kubernetes.io/instance", "posit.team/site"}, in[0].MatchLabelKeys)
}

func TestComponentSpecTopologySpreadConstraints_InstanceOnlyMatchLabelKey(t *testing.T) {
	r := require.New(t)
	// Listing only the instance key keeps the full selector and drops the key from matchLabelKeys,
	// so Deployments get only the pod-template-hash default.
	in := []corev1.TopologySpreadConstraint{{
		TopologyKey: "kubernetes.io/arch", MatchLabelKeys: []string{"app.kubernetes.io/instance"},
	}}
	full := []metav1.LabelSelectorRequirement{
		{Key: "app.kubernetes.io/instance", Operator: metav1.LabelSelectorOpIn, Values: []string{"fiona"}},
		{Key: "posit.team/site", Operator: metav1.LabelSelectorOpIn, Values: []string{"tfs"}},
	}
	out := v1beta1.ComponentSpecTopologySpreadConstraints(in, fakeLabeler(), false)
	r.Equal(full, out[0].LabelSelector.MatchExpressions)
	r.Nil(out[0].MatchLabelKeys)
	out = v1beta1.ComponentSpecTopologySpreadConstraints(in, fakeLabeler(), true)
	r.Equal(full, out[0].LabelSelector.MatchExpressions)
	r.Equal([]string{"pod-template-hash"}, out[0].MatchLabelKeys)
	r.Equal([]string{"app.kubernetes.io/instance"}, in[0].MatchLabelKeys)
}

func TestComponentSpecTopologySpreadConstraints_KeepsEmptyUserSelector(t *testing.T) {
	r := require.New(t)
	in := []corev1.TopologySpreadConstraint{{TopologyKey: "kubernetes.io/arch", LabelSelector: &metav1.LabelSelector{}}}

	out := v1beta1.ComponentSpecTopologySpreadConstraints(in, fakeLabeler(), true)

	r.Equal(&metav1.LabelSelector{}, out[0].LabelSelector)
	r.Equal([]string{"pod-template-hash"}, out[0].MatchLabelKeys)
}

func TestComponentSpecTopologySpreadConstraints_UserListedPodTemplateHashNotDuplicated(t *testing.T) {
	r := require.New(t)
	in := []corev1.TopologySpreadConstraint{{
		TopologyKey: "kubernetes.io/arch", MatchLabelKeys: []string{"pod-template-hash"},
	}}

	out := v1beta1.ComponentSpecTopologySpreadConstraints(in, fakeLabeler(), true)

	r.Equal([]string{"pod-template-hash"}, out[0].MatchLabelKeys)
	r.Equal([]metav1.LabelSelectorRequirement{
		{Key: "app.kubernetes.io/instance", Operator: metav1.LabelSelectorOpIn, Values: []string{"fiona"}},
		{Key: "posit.team/site", Operator: metav1.LabelSelectorOpIn, Values: []string{"tfs"}},
	}, out[0].LabelSelector.MatchExpressions)
}

func TestComponentSpecTopologySpreadConstraints_DoesNotMutateInput(t *testing.T) {
	r := require.New(t)
	in := []corev1.TopologySpreadConstraint{{MaxSkew: 1, TopologyKey: "kubernetes.io/arch", WhenUnsatisfiable: corev1.DoNotSchedule}}

	out := v1beta1.ComponentSpecTopologySpreadConstraints(in, fakeLabeler(), true)
	out[0].MatchLabelKeys[0] = "changed"
	out[0].LabelSelector.MatchExpressions[0].Values[0] = "changed"

	r.Nil(in[0].LabelSelector)
	r.Nil(in[0].MatchLabelKeys)
}
