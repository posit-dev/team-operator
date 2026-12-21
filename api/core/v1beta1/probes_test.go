package v1beta1

import (
	"testing"

	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"
)

func defaultHTTPProbe() *corev1.Probe {
	return &corev1.Probe{
		ProbeHandler: corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{
			Path: "/__ping__", Port: intstr.FromString("http"),
		}},
		InitialDelaySeconds: 3, TimeoutSeconds: 3, PeriodSeconds: 5, SuccessThreshold: 1, FailureThreshold: 3,
	}
}

func TestMergeProbe_NilOverrideKeepsDefault(t *testing.T) {
	d := defaultHTTPProbe()
	got := MergeProbe(d, nil)
	require.Equal(t, d, got)
	require.NotSame(t, d, got, "the default is copied, not shared")
}

func TestMergeProbe_NilDefaultTakesOverride(t *testing.T) {
	o := &corev1.Probe{PeriodSeconds: 9}
	require.Equal(t, o, MergeProbe(nil, o))
}

func TestMergeProbe_OnlySetFieldsWin(t *testing.T) {
	d := defaultHTTPProbe()
	got := MergeProbe(d, &corev1.Probe{PeriodSeconds: 10, FailureThreshold: 30})
	require.Equal(t, int32(10), got.PeriodSeconds)
	require.Equal(t, int32(30), got.FailureThreshold)
	// untouched
	require.Equal(t, int32(3), got.InitialDelaySeconds)
	require.Equal(t, int32(3), got.TimeoutSeconds)
	require.Equal(t, int32(1), got.SuccessThreshold)
	require.Equal(t, "/__ping__", got.HTTPGet.Path)
	require.Equal(t, intstr.FromString("http"), got.HTTPGet.Port)
	// the default is not changed
	require.Equal(t, int32(5), d.PeriodSeconds)
}

func TestMergeProbe_PartialHTTPGetKeepsTheRest(t *testing.T) {
	got := MergeProbe(defaultHTTPProbe(), &corev1.Probe{
		ProbeHandler: corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{Path: "/healthz", Scheme: corev1.URISchemeHTTPS}},
	})
	require.Equal(t, "/healthz", got.HTTPGet.Path)
	require.Equal(t, corev1.URISchemeHTTPS, got.HTTPGet.Scheme)
	require.Equal(t, intstr.FromString("http"), got.HTTPGet.Port, "port stays the named http port")

	got = MergeProbe(defaultHTTPProbe(), &corev1.Probe{
		ProbeHandler: corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{Port: intstr.FromInt32(9000)}},
	})
	require.Equal(t, "/__ping__", got.HTTPGet.Path)
	require.Equal(t, intstr.FromInt32(9000), got.HTTPGet.Port)
}

func TestMergeProbe_OtherHandlerReplacesTheDefault(t *testing.T) {
	got := MergeProbe(defaultHTTPProbe(), &corev1.Probe{
		ProbeHandler: corev1.ProbeHandler{Exec: &corev1.ExecAction{Command: []string{"true"}}},
	})
	require.Nil(t, got.HTTPGet)
	require.Equal(t, []string{"true"}, got.Exec.Command)
	require.Equal(t, int32(5), got.PeriodSeconds)

	got = MergeProbe(defaultHTTPProbe(), &corev1.Probe{
		ProbeHandler: corev1.ProbeHandler{TCPSocket: &corev1.TCPSocketAction{Port: intstr.FromString("http")}},
	})
	require.Nil(t, got.HTTPGet)
	require.NotNil(t, got.TCPSocket)
}

func TestMergeProbe_TerminationGracePeriod(t *testing.T) {
	got := MergeProbe(defaultHTTPProbe(), &corev1.Probe{TerminationGracePeriodSeconds: ptr.To(int64(5))})
	require.Equal(t, int64(5), *got.TerminationGracePeriodSeconds)
}

func TestProbesSpec_LivenessWithoutStartup(t *testing.T) {
	var nilSpec *ProbesSpec
	require.False(t, nilSpec.LivenessWithoutStartup())
	require.False(t, (&ProbesSpec{Startup: &corev1.Probe{}}).LivenessWithoutStartup())
	require.False(t, (&ProbesSpec{Liveness: &corev1.Probe{}, Startup: &corev1.Probe{}}).LivenessWithoutStartup())
	require.True(t, (&ProbesSpec{Liveness: &corev1.Probe{}}).LivenessWithoutStartup())
}
