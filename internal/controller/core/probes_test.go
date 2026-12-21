package core

import (
	"testing"

	"github.com/posit-dev/team-operator/api/core/v1beta1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
)

func TestResolveProbes_DefaultsKeepToday(t *testing.T) {
	readiness := httpProbe("/health-check", 3, defaultReadinessProbeTimeoutSeconds, defaultReadinessProbePeriodSeconds, 3)
	startup, ready, live := resolveProbes(nil, "/health-check", readiness, nil)
	assert.Nil(t, startup, "no startup probe unless asked for")
	assert.Nil(t, live, "no liveness probe unless asked for")
	require.NotNil(t, ready)
	assert.Equal(t, int32(3), ready.InitialDelaySeconds)
	assert.Equal(t, int32(5), ready.PeriodSeconds)
	assert.Equal(t, int32(3), ready.FailureThreshold)
}

func TestResolveProbes_PackageManagerKeepsItsLiveness(t *testing.T) {
	live := httpProbe("/__ping__", 10, 2, 5, 10)
	_, _, got := resolveProbes(nil, "/__ping__", httpProbe("/__ping__", 3, 3, 5, 2), live)
	require.NotNil(t, got)
	assert.Equal(t, int32(10), got.InitialDelaySeconds)
	assert.Equal(t, int32(10), got.FailureThreshold)

	_, _, got = resolveProbes(&v1beta1.ProbesSpec{Liveness: &corev1.Probe{PeriodSeconds: 20}}, "/__ping__", httpProbe("/__ping__", 3, 3, 5, 2), live)
	assert.Equal(t, int32(20), got.PeriodSeconds)
	assert.Equal(t, int32(10), got.FailureThreshold, "unset fields keep the Package Manager default")
}

func TestResolveProbes_StartupAndLivenessAreMergedOverTheirDefaults(t *testing.T) {
	spec := &v1beta1.ProbesSpec{
		Startup:   &corev1.Probe{FailureThreshold: 90},
		Liveness:  &corev1.Probe{PeriodSeconds: 20},
		Readiness: &corev1.Probe{TimeoutSeconds: 8, FailureThreshold: 6},
	}
	startup, ready, live := resolveProbes(spec, "/health-check", httpProbe("/health-check", 3, 3, 5, 3), nil)

	require.NotNil(t, startup)
	assert.Equal(t, "/health-check", startup.HTTPGet.Path, "handler defaults to the health endpoint")
	assert.Equal(t, "http", startup.HTTPGet.Port.StrVal)
	assert.Equal(t, int32(10), startup.PeriodSeconds, "default period")
	assert.Equal(t, int32(90), startup.FailureThreshold, "user value")

	require.NotNil(t, live)
	assert.Equal(t, int32(20), live.PeriodSeconds)
	assert.Equal(t, int32(6), live.FailureThreshold, "default failure threshold")
	assert.Equal(t, int32(30), live.InitialDelaySeconds, "default delay")

	assert.Equal(t, int32(8), ready.TimeoutSeconds)
	assert.Equal(t, int32(6), ready.FailureThreshold)
	assert.Equal(t, int32(5), ready.PeriodSeconds, "unset readiness fields keep today's value")
	assert.Equal(t, int32(3), ready.InitialDelaySeconds)
}
