// SPDX-License-Identifier: MIT
// Copyright (c) 2023-2026 Posit Software, PBC

package v1beta1

import (
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

// ProbesSpec configures the startup, readiness and liveness probes of a product's server container.
//
// Each probe is a standard Kubernetes probe that is merged over the operator's default for that probe: any
// field that is set wins, any field left out keeps the default. The handler defaults to an HTTP GET on the
// product's health endpoint and the container's "http" port, so `{periodSeconds: 10, failureThreshold: 30}`
// is a complete probe. Setting exec, tcpSocket or grpc replaces the default handler.
//
// A zero number means "not set", so a probe cannot be given an initialDelaySeconds of 0 when the default is
// higher. This comes from the upstream Kubernetes Probe type, whose int32 fields cannot tell 0 from unset; it is
// a known limitation, not a bug in the merge.
type ProbesSpec struct {
	// Startup holds off the other probes until the container has started, so a slow start does not need
	// loose readiness or liveness settings. Not set by default: a product that is running but never reports
	// healthy (for example an unlicensed Workbench) would be restarted instead of just staying not ready.
	// When set, the default is the health endpoint with periodSeconds 10 and failureThreshold 60 (about ten minutes).
	// +optional
	Startup *corev1.Probe `json:"startup,omitempty"`

	// Readiness decides whether the pod receives traffic. Defaults to the timings the operator has always used.
	// +optional
	Readiness *corev1.Probe `json:"readiness,omitempty"`

	// Liveness restarts a container that stops answering. Not set by default for Workbench and Connect (Package
	// Manager keeps its existing liveness probe). When set the default is the health endpoint with
	// initialDelaySeconds 30, periodSeconds 10, timeoutSeconds 5 and failureThreshold 6. Set Startup as well:
	// without it a slow start can be killed by this probe, and the operator logs a warning.
	// +optional
	Liveness *corev1.Probe `json:"liveness,omitempty"`
}

// LivenessWithoutStartup reports whether liveness is set but startup is not.
func (p *ProbesSpec) LivenessWithoutStartup() bool {
	return p != nil && p.Liveness != nil && p.Startup == nil
}

// MergeProbe returns def with every field that over sets applied on top. Neither argument is changed.
// A nil over returns a copy of def; a nil def returns a copy of over.
func MergeProbe(def, over *corev1.Probe) *corev1.Probe {
	if over == nil {
		return def.DeepCopy()
	}
	if def == nil {
		return over.DeepCopy()
	}
	out := def.DeepCopy()
	o := over.DeepCopy()

	switch {
	case o.Exec != nil || o.TCPSocket != nil || o.GRPC != nil:
		out.ProbeHandler = o.ProbeHandler
	case o.HTTPGet != nil:
		if out.HTTPGet == nil {
			out.ProbeHandler = o.ProbeHandler
			break
		}
		h := out.HTTPGet
		if o.HTTPGet.Path != "" {
			h.Path = o.HTTPGet.Path
		}
		if !portUnset(o.HTTPGet.Port) {
			h.Port = o.HTTPGet.Port
		}
		if o.HTTPGet.Host != "" {
			h.Host = o.HTTPGet.Host
		}
		if o.HTTPGet.Scheme != "" {
			h.Scheme = o.HTTPGet.Scheme
		}
		// Headers replace the default list instead of merging with it. The defaults set no headers today; if they
		// ever do, merge by header name here so a user header does not drop the operator's ones.
		if len(o.HTTPGet.HTTPHeaders) > 0 {
			h.HTTPHeaders = o.HTTPGet.HTTPHeaders
		}
	}

	if o.InitialDelaySeconds > 0 {
		out.InitialDelaySeconds = o.InitialDelaySeconds
	}
	if o.TimeoutSeconds > 0 {
		out.TimeoutSeconds = o.TimeoutSeconds
	}
	if o.PeriodSeconds > 0 {
		out.PeriodSeconds = o.PeriodSeconds
	}
	if o.SuccessThreshold > 0 {
		out.SuccessThreshold = o.SuccessThreshold
	}
	if o.FailureThreshold > 0 {
		out.FailureThreshold = o.FailureThreshold
	}
	if o.TerminationGracePeriodSeconds != nil {
		out.TerminationGracePeriodSeconds = o.TerminationGracePeriodSeconds
	}
	return out
}

func portUnset(p intstr.IntOrString) bool {
	return p.Type == intstr.Int && p.IntVal == 0 || p.Type == intstr.String && p.StrVal == ""
}
