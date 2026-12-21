// SPDX-License-Identifier: MIT
// Copyright (c) 2023-2026 Posit Software, PBC

package core

import (
	"github.com/go-logr/logr"
	"github.com/posit-dev/team-operator/api/core/v1beta1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

// httpProbe is an HTTP GET probe on the container's "http" port.
func httpProbe(path string, initialDelay, timeout, period, failure int32) *corev1.Probe {
	return &corev1.Probe{
		ProbeHandler: corev1.ProbeHandler{
			HTTPGet: &corev1.HTTPGetAction{
				Path: path,
				Port: intstr.IntOrString{Type: intstr.String, StrVal: "http"},
			},
		},
		InitialDelaySeconds: initialDelay,
		TimeoutSeconds:      timeout,
		PeriodSeconds:       period,
		SuccessThreshold:    1,
		FailureThreshold:    failure,
	}
}

// defaultStartupProbe is the base a user's probes.startup is merged over: ten seconds apart, sixty tries.
func defaultStartupProbe(path string) *corev1.Probe {
	return httpProbe(path, 0, defaultReadinessProbeTimeoutSeconds, 10, 60)
}

// defaultLivenessProbe is the base a user's probes.liveness is merged over when the product has no liveness
// probe of its own: patient on purpose, because a restart costs more than a slow answer.
func defaultLivenessProbe(path string) *corev1.Probe {
	return httpProbe(path, 30, 5, 10, 6)
}

// resolveProbes returns the startup, readiness and liveness probes for a product container.
//
//   - readiness is the product's default with the user's probes.readiness merged over it;
//   - liveness is the product's default (nil when it has none) with the user's probes.liveness merged over it;
//     a product without a default liveness probe only gets one when the user sets it;
//   - startup is only set when the user sets probes.startup, merged over defaultStartupProbe.
//
// A startup probe is off by default because a product that is running but never reports healthy (for example
// Workbench without a valid license answers 500 on /health-check) would be restarted forever instead of just
// staying not ready.
func resolveProbes(spec *v1beta1.ProbesSpec, healthPath string, readiness, liveness *corev1.Probe) (startup, ready, live *corev1.Probe) {
	var s, r, l *corev1.Probe
	if spec != nil {
		s, r, l = spec.Startup, spec.Readiness, spec.Liveness
	}
	ready = v1beta1.MergeProbe(readiness, r)
	switch {
	case liveness != nil:
		live = v1beta1.MergeProbe(liveness, l)
	case l != nil:
		live = v1beta1.MergeProbe(defaultLivenessProbe(healthPath), l)
	}
	if s != nil {
		startup = v1beta1.MergeProbe(defaultStartupProbe(healthPath), s)
	}
	return startup, ready, live
}

// warnProbes logs when liveness is set without startup: a slow start can then be killed by the liveness probe.
// spec may be nil: LivenessWithoutStartup handles a nil receiver and returns false.
func warnProbes(l logr.Logger, spec *v1beta1.ProbesSpec) {
	if spec.LivenessWithoutStartup() {
		l.Info("WARNING: probes.liveness is set without probes.startup; a slow start can be restarted by the liveness probe. Set probes.startup too.")
	}
}
