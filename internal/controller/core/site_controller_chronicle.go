package core

import (
	"context"

	"github.com/go-logr/logr"
	"github.com/posit-dev/team-operator/api/core/v1beta1"
	"github.com/posit-dev/team-operator/api/product"
	"github.com/posit-dev/team-operator/internal"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	controllerruntime "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func (r *SiteReconciler) reconcileChronicle(ctx context.Context, req controllerruntime.Request, site *v1beta1.Site) error {

	l := r.GetLogger(ctx).WithValues(
		"event", "reconcile-chronicle",
	)

	chronicleLogLevel := v1beta1.ChronicleServiceLogLevelInfo
	if site.Spec.Debug {
		chronicleLogLevel = v1beta1.ChronicleServiceLogLevelDebug
	}

	chronicleLogFormat := v1beta1.ChronicleServiceLogFormatText

	if site.Spec.LogFormat == product.LogFormatJson {
		chronicleLogFormat = v1beta1.ChronicleServiceLogFormatJson
	}

	chronicleServerImage := site.Spec.Chronicle.Image

	chronicle := &v1beta1.Chronicle{
		ObjectMeta: v1.ObjectMeta{
			Name:      req.Name,
			Namespace: req.Namespace,
		},
	}

	if _, err := internal.CreateOrUpdateResource(ctx, r.Client, r.Scheme, l, chronicle, site, func() error {
		chronicle.Labels = map[string]string{
			v1beta1.ManagedByLabelKey: LabelManagedByValue,
		}
		// Suspended is intentionally absent: CreateOrUpdate does a full spec
		// replacement (regular Update, not SSA), so any prior Suspended=true is
		// cleared when Chronicle is re-enabled.
		chronicle.Spec = v1beta1.ChronicleSpec{
			AwsAccountId:         site.Spec.AwsAccountId,
			ClusterDate:          site.Spec.ClusterDate,
			WorkloadCompoundName: site.Spec.WorkloadCompoundName,
			Config: v1beta1.ChronicleConfig{
				Http: &v1beta1.ChronicleHttpConfig{
					Listen: ":5252",
				},
				Logging: &v1beta1.ChronicleLoggingConfig{
					ServiceLog:       "STDOUT",
					ServiceLogLevel:  chronicleLogLevel,
					ServiceLogFormat: chronicleLogFormat,
				},
				Metrics: &v1beta1.ChronicleMetricsConfig{
					Enabled: true,
				},
				Profiling: &v1beta1.ChronicleProfilingConfig{
					Enabled: false,
					Listen:  ":3030",
				},
				// -- NOTE: the storage settings are set below
				S3Storage:    nil,
				LocalStorage: nil,
				// ^^ NOTE: the storage settings are set below
			},
			ImagePullSecrets:          site.Spec.ImagePullSecrets,
			NodeSelector:              site.Spec.Chronicle.NodeSelector,
			TopologySpreadConstraints: site.Spec.Chronicle.TopologySpreadConstraints,
			Resources:                 site.Spec.Chronicle.Resources,
			AddEnv:                    site.Spec.Chronicle.AddEnv,
			Image:                     chronicleServerImage,
		}

		// configure storage mechanism based on whether s3 bucket is set...
		if site.Spec.Chronicle.S3Bucket == "" {
			chronicle.Spec.Config.LocalStorage = &v1beta1.ChronicleLocalStorageConfig{
				Enabled:  true,
				Location: "/var/lib/posit-chronicle/data",
			}
		} else {
			// using s3 storage...
			chronicle.Spec.Config.S3Storage = &v1beta1.ChronicleS3StorageConfig{
				Enabled: true,
				Bucket:  site.Spec.Chronicle.S3Bucket,
				Prefix:  site.Name + "/chr-v0",
				Region:  product.GetAWSRegion(),
			}
		}
		return nil
	}); err != nil {
		l.Error(err, "error creating chronicle")
		return err
	}
	return nil
}

// disableChronicle suspends Chronicle by marking the existing Chronicle CR with Suspended=true.
// The Chronicle controller then removes serving resources (Deployment/Service/Ingress) while
// preserving any configuration.
//
// If no Chronicle CR exists yet (Chronicle was never enabled), this is a no-op.
// When Chronicle is re-enabled, reconcileChronicle overwrites Suspended back to nil and
// performs a full reconcile.
func (r *SiteReconciler) disableChronicle(ctx context.Context, req controllerruntime.Request, l logr.Logger) error {
	l = l.WithValues("event", "disable-chronicle")

	chronicle := &v1beta1.Chronicle{}
	if err := r.Get(ctx, client.ObjectKey{Name: req.Name, Namespace: req.Namespace}, chronicle); err != nil {
		if apierrors.IsNotFound(err) {
			l.Info("Chronicle CR not found, nothing to suspend")
			return nil
		}
		return err
	}

	if chronicle.Spec.Suspended != nil && *chronicle.Spec.Suspended {
		l.Info("Chronicle already suspended")
		return nil
	}

	patch := client.MergeFrom(chronicle.DeepCopy())
	suspended := true
	chronicle.Spec.Suspended = &suspended
	if err := r.Patch(ctx, chronicle, patch); err != nil {
		l.Error(err, "error suspending Chronicle CR")
		return err
	}

	l.Info("Chronicle CR suspended")
	return nil
}

// cleanupChronicle deletes the Chronicle CR when teardown=true.
//
// WARNING: This is a DESTRUCTIVE operation. Deleting the Chronicle CR triggers the Chronicle
// finalizer which permanently destroys:
//   - All deployed Kubernetes resources
//   - Local EmptyDir volumes (if configured)
//
// Note: S3 data is NOT deleted by the operator; the S3 bucket must be cleaned up separately.
// Chronicle does not use a database or persistent volumes like other products.
//
// This is triggered by Site.Spec.Chronicle.Teardown=true (when Enabled=false).
// Re-enabling Chronicle after teardown will start fresh.
func (r *SiteReconciler) cleanupChronicle(ctx context.Context, req controllerruntime.Request, l logr.Logger) error {
	l = l.WithValues("event", "cleanup-chronicle")

	chronicleKey := client.ObjectKey{Name: req.Name, Namespace: req.Namespace}
	if err := internal.BasicDelete(ctx, r, l, chronicleKey, &v1beta1.Chronicle{}); err != nil {
		return err
	}

	return nil
}
