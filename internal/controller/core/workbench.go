package core

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-logr/logr"
	"github.com/pkg/errors"
	positcov1beta1 "github.com/posit-dev/team-operator/api/core/v1beta1"
	"github.com/posit-dev/team-operator/api/product"
	"github.com/posit-dev/team-operator/api/templates"
	"github.com/posit-dev/team-operator/internal"
	"github.com/posit-dev/team-operator/internal/db"
	"github.com/posit-dev/team-operator/internal/status"
	"github.com/traefik/traefik/v3/pkg/config/dynamic"
	"github.com/traefik/traefik/v3/pkg/provider/kubernetes/crd/traefikio/v1alpha1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	kerrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	secretstorev1 "sigs.k8s.io/secrets-store-csi-driver/apis/v1"
)

//+kubebuilder:rbac:namespace=posit-team,groups="",resources=configmaps,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:namespace=posit-team,groups="",resources=persistentvolumeclaims,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:namespace=posit-team,groups="",resources=secrets,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:namespace=posit-team,groups="",resources=serviceaccounts,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:namespace=posit-team,groups="",resources=services,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:namespace=posit-team,groups=apps,resources=deployments,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:namespace=posit-team,groups=networking.k8s.io,resources=ingresses,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:namespace=posit-team,groups=rbac.authorization.k8s.io,resources=rolebindings,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:namespace=posit-team,groups=rbac.authorization.k8s.io,resources=roles,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:namespace=posit-team,groups=secrets-store.csi.x-k8s.io,resources=secretproviderclasses,verbs=get;list;watch;create;update;patch;delete

var dbHostRegexp = regexp.MustCompile(`(:\/\/)?(?P<host>[a-zA-Z0-9\.\-]+)(?P<port>:[0-9]+)?`)
var portRegexp = regexp.MustCompile(`[0-9]+`)
var invalidCharacters = regexp.MustCompile("[^a-z0-9]") // do not glob, lest we lose uniqueness

var azureDatabricksRegexp = regexp.MustCompile("azuredatabricks\\.net")

// postgresMaxIdentifierLength is Postgres's NAMEDATALEN-1 limit for database/role names.
const postgresMaxIdentifierLength = 63

// truncateForPostgresIdentifier bounds name to postgresMaxIdentifierLength, trimming any
// trailing separator left dangling by the cut.
func truncateForPostgresIdentifier(name string) string {
	if len(name) <= postgresMaxIdentifierLength {
		return name
	}
	return strings.TrimRight(name[:postgresMaxIdentifierLength], "-_")
}

const defaultWorkbenchReadinessProbePath = "/health-check"

const (
	defaultReadinessProbeTimeoutSeconds int32 = 3
	defaultReadinessProbePeriodSeconds  int32 = 5
)

func workbenchReadinessProbePath(w *positcov1beta1.Workbench) string {
	if w.Spec.ReadinessProbePath != nil && *w.Spec.ReadinessProbePath != "" {
		return *w.Spec.ReadinessProbePath
	}
	return defaultWorkbenchReadinessProbePath
}

// FetchAndSetClientSecretForAzureDatabricks will check to see whether AzureDatabricks is in use... if it is,
// it will fetch the secret from the secret manager and modify the Spec in-place...
func (r *WorkbenchReconciler) FetchAndSetClientSecretForAzureDatabricks(ctx context.Context, req ctrl.Request, w *positcov1beta1.Workbench) error {
	l := r.GetLogger(ctx)

	if w.Spec.SecretConfig.WorkbenchSecretIniConfig.Databricks != nil {
		for _, v := range w.Spec.SecretConfig.WorkbenchSecretIniConfig.Databricks {
			if azureDatabricksRegexp.MatchString(v.Url) {

				// matched azure url... fetch and set the client secret

				// TODO: ideally this secret would not be read by the operator...
				//   but that means we need a way to "mount" the secret by env var / etc.
				clientSecretName := fmt.Sprintf("dev-client-secret-%s", v.ClientId)
				if cs, err := product.FetchSecret(ctx, r, req, w.Spec.Secret.Type, w.Spec.Secret.VaultName, clientSecretName); err != nil {
					l.Error(err, "error fetching client secret for databricks azure")
					return err
				} else {
					v.ClientSecret = cs
				}
			}
		}
	}
	return nil
}

func (r *WorkbenchReconciler) ReconcileWorkbench(ctx context.Context, req ctrl.Request, w *positcov1beta1.Workbench) (ctrl.Result, error) {
	l := r.GetLogger(ctx).WithValues(
		"event", "reconcile-workbench",
		"product", "workbench",
	)

	// If suspended, clean up serving resources but preserve data
	if w.Spec.Suspended != nil && *w.Spec.Suspended {
		// Capture patch base before suspend so any future in-memory mutations are included in the diff
		patchBase := client.MergeFrom(w.DeepCopy())
		res, err := r.suspendDeployedService(ctx, req, w)
		if err != nil {
			if patchErr := status.PatchErrorStatus(ctx, r.Status(), w, patchBase, &w.Status.Conditions, w.Generation, err); patchErr != nil {
				l.Error(patchErr, "Error patching error status")
			}
			return res, err
		}
		if patchErr := status.PatchSuspendedStatus(ctx, r.Status(), w, patchBase, &w.Status.Conditions, w.Generation, &w.Status.ObservedGeneration, &w.Status.Ready, &w.Status.Version); patchErr != nil {
			l.Error(patchErr, "Error patching suspended status")
			return res, patchErr
		}
		return res, nil
	}

	// Save a copy for status patching
	patchBase := client.MergeFrom(w.DeepCopy())

	// Set observed generation and progressing condition
	w.Status.ObservedGeneration = w.Generation
	status.SetProgressing(&w.Status.Conditions, w.Generation, metav1.ConditionTrue, status.ReasonReconciling, "Reconciliation in progress")

	// TODO: should do formal spec validation / correction...

	// check for deprecated databricks location (we did not remove this yet for backwards compat and to allow an upgrade path)
	// basically... the operator should only issue this error when the site has not yet reconciled
	if w.Spec.Config.Databricks != nil && len(w.Spec.Config.Databricks) > 0 {
		err := errors.New("the Databricks configuration should be in SecretConfig, not Config")
		l.Error(err, "invalid workbench specification")
		if patchErr := status.PatchErrorStatus(ctx, r.Status(), w, patchBase, &w.Status.Conditions, w.Generation, err); patchErr != nil {
			l.Error(patchErr, "Error patching error status")
		}
		return ctrl.Result{}, err
	}

	// create database
	secretKey := "dev-db-password"
	if err := db.EnsureDatabaseExists(ctx, r, req, w, w.Spec.DatabaseConfig, w.ComponentName(), "", []string{}, w.Spec.Secret, w.Spec.WorkloadSecret, w.Spec.MainDatabaseCredentialSecret, secretKey); err != nil {
		l.Error(err, "error creating database", "database", w.ComponentName())
		if patchErr := status.PatchErrorStatus(ctx, r.Status(), w, patchBase, &w.Status.Conditions, w.Generation, err); patchErr != nil {
			l.Error(patchErr, "Error patching error status")
		}
		return ctrl.Result{}, err
	}

	// NOTE: we do not retain this value locally. Instead, we just reference the key in the Status
	// TODO: we probably do not need to create this... it goes in a provisioning secret intentionally now...?
	if _, err := internal.EnsureWorkbenchSecretKey(ctx, w, r, req, w); err != nil {
		l.Error(err, "error ensuring that provisioning key exists")
		if patchErr := status.PatchErrorStatus(ctx, r.Status(), w, patchBase, &w.Status.Conditions, w.Generation, err); patchErr != nil {
			l.Error(patchErr, "Error patching error status")
		}
		return ctrl.Result{}, err
	} else {
		l.Info("successfully created or retrieved provisioning key value")
	}

	// update the status with the secret reference
	w.Status.KeySecretRef = corev1.SecretReference{
		Name:      w.KeySecretName(),
		Namespace: req.Namespace,
	}

	// define database stuff
	matches := dbHostRegexp.FindStringSubmatch(w.Spec.DatabaseConfig.Host)
	hostIndex := dbHostRegexp.SubexpIndex("host")
	portIndex := dbHostRegexp.SubexpIndex("port")
	justHost := matches[hostIndex]
	justPort := portRegexp.FindString(matches[portIndex])

	dbName := invalidCharacters.ReplaceAllString(w.ComponentName(), "_")
	w.Spec.SecretConfig.Database = &positcov1beta1.WorkbenchDatabaseConfig{
		Provider: positcov1beta1.WorkbenchDatabaseProviderPostgres,
		Database: dbName,
		Port:     justPort,
		Host:     justHost,
		Username: dbName,
		// FYI: Password is set via env var in the CreateSecretVolumeFactory
	}

	// A separate role from dbName, since WORKBENCH_POSTGRES_PASSWORD is shared by
	// database.conf and audit-database.conf and can't carry two different passwords.
	if w.Spec.AuditDatabaseEnabled {
		auditComponentName := truncateForPostgresIdentifier(fmt.Sprintf("%s-audit", w.ComponentName()))
		auditSecretKey := "dev-audit-db-password"
		if err := db.EnsureDatabaseExists(ctx, r, req, w, w.Spec.DatabaseConfig, auditComponentName, "", []string{}, w.Spec.Secret, w.Spec.WorkloadSecret, w.Spec.MainDatabaseCredentialSecret, auditSecretKey); err != nil {
			l.Error(err, "error creating database", "database", auditComponentName)
			if patchErr := status.PatchErrorStatus(ctx, r.Status(), w, patchBase, &w.Status.Conditions, w.Generation, err); patchErr != nil {
				l.Error(patchErr, "Error patching error status")
			}
			return ctrl.Result{}, err
		}

		auditDbName := invalidCharacters.ReplaceAllString(auditComponentName, "_")
		auditPassword, err := product.FetchSecret(ctx, r, req, w.Spec.Secret.Type, w.Spec.Secret.VaultName, auditSecretKey)
		if err != nil {
			l.Error(err, "error fetching audit database password")
			if patchErr := status.PatchErrorStatus(ctx, r.Status(), w, patchBase, &w.Status.Conditions, w.Generation, err); patchErr != nil {
				l.Error(patchErr, "Error patching error status")
			}
			return ctrl.Result{}, err
		}

		w.Spec.SecretConfig.AuditDatabase = &positcov1beta1.WorkbenchAuditDatabaseConfig{
			Provider: positcov1beta1.WorkbenchDatabaseProviderPostgres,
			Database: auditDbName,
			Port:     justPort,
			Host:     justHost,
			Username: auditDbName,
			Password: auditPassword,
		}
	}

	// fetch azure secret, if databricks is involved
	if err := r.FetchAndSetClientSecretForAzureDatabricks(ctx, req, w); err != nil {
		l.Error(err, "error fetching client secret for databricks azure. Not fatal")
	}

	// now create the service itself
	res, err := r.ensureDeployedService(ctx, req, w)
	if err != nil {
		l.Error(err, "error deploying service")
		if patchErr := status.PatchErrorStatus(ctx, r.Status(), w, patchBase, &w.Status.Conditions, w.Generation, err); patchErr != nil {
			l.Error(patchErr, "Error patching error status")
		}
		return res, err
	}

	// Check deployment health
	deploy := &appsv1.Deployment{}
	if err := r.Get(ctx, client.ObjectKey{Name: w.ComponentName(), Namespace: req.Namespace}, deploy); err != nil {
		l.Error(err, "error fetching deployment for status")
		if patchErr := status.PatchErrorStatus(ctx, r.Status(), w, patchBase, &w.Status.Conditions, w.Generation, err); patchErr != nil {
			l.Error(patchErr, "Error patching error status")
		}
		return ctrl.Result{}, err
	}

	status.SetDeploymentHealth(&w.Status.Conditions, w.Generation, deploy.Status.ReadyReplicas, status.DesiredReplicas(deploy.Spec.Replicas))
	w.Status.Version = status.ExtractVersion(w.Spec.Image)
	w.Status.Ready = status.IsReady(w.Status.Conditions)

	// Patch status
	if err := r.Status().Patch(ctx, w, patchBase); err != nil {
		l.Error(err, "Error patching status")
		return ctrl.Result{}, err
	}

	return ctrl.Result{}, nil
}

var defaultWorkbenchVolumeSize = resource.MustParse("2Gi")

// workbenchDefaultResources is the fallback resource requirements for the
// Workbench server container when the spec does not override them.
// Default requests sourced from the published Posit Helm chart `rstudio-workbench`
// (docs.posit.co/helm). Requests only, no limits — deliberate; differs from
// Flightdeck, which sets limits.
var workbenchDefaultResources = corev1.ResourceRequirements{
	Requests: corev1.ResourceList{
		corev1.ResourceCPU:    resource.MustParse("100m"),
		corev1.ResourceMemory: resource.MustParse("2Gi"),
	},
}

func (r *WorkbenchReconciler) CspMiddleware(w *positcov1beta1.Workbench) string {
	return fmt.Sprintf("%s-csp", w.ComponentName())
}

func (r *WorkbenchReconciler) ForwardMiddleware(w *positcov1beta1.Workbench) string {
	return fmt.Sprintf("%s-forward", w.ComponentName())
}

func (r *WorkbenchReconciler) HeadersMiddleware(w *positcov1beta1.Workbench) string {
	return fmt.Sprintf("%s-headers", w.ComponentName())
}

func (r *WorkbenchReconciler) deployTraefikMiddlewares(ctx context.Context, req ctrl.Request, w *positcov1beta1.Workbench) error {
	l := r.GetLogger(ctx).WithValues(
		"function", "deployTraefikMiddlewares",
	)

	if err := internal.DeployTraefikForwardMiddleware(ctx, req, r.Client, r.Scheme, l, r.ForwardMiddleware(w), w); err != nil {
		return err
	}

	cspMiddleware := &v1alpha1.Middleware{
		ObjectMeta: metav1.ObjectMeta{
			Name:      r.CspMiddleware(w),
			Namespace: req.Namespace,
		},
	}

	l.Info("CREATING CSP traefik middleware...")
	if _, err := internal.CreateOrUpdateResource(ctx, r.Client, r.Scheme, l, cspMiddleware, w, func() error {
		cspMiddleware.Labels = w.KubernetesLabels()
		cspMiddleware.Spec = v1alpha1.MiddlewareSpec{
			Headers: &dynamic.Headers{
				// allow the product to be iframed within the parent
				// TODO: there is a risk of overriding other CSPs here...
				//  this also gets simpler if we use the same domain...
				ContentSecurityPolicy: fmt.Sprintf("frame-ancestors %s 'self';", w.Spec.ParentUrl),
			},
		}
		return nil
	}); err != nil {
		l.Error(err, "Error creating or updating CSP Middleware")
		return err
	}
	l.Info("DONE creating CSP traefik middleware...")

	headersMiddleware := &v1alpha1.Middleware{
		ObjectMeta: metav1.ObjectMeta{
			Name:      r.HeadersMiddleware(w),
			Namespace: req.Namespace,
		},
	}

	l.Info("CREATING HEADERS traefik middleware...")
	if _, err := internal.CreateOrUpdateResource(ctx, r.Client, r.Scheme, l, headersMiddleware, w, func() error {
		headersMiddleware.Labels = w.KubernetesLabels()
		headersMiddleware.Spec = v1alpha1.MiddlewareSpec{
			Headers: &dynamic.Headers{
				CustomRequestHeaders: map[string]string{
					"X-Rstudio-Request": fmt.Sprintf("https://%s", w.Spec.Url), // setting this prevents Workbench from including port :443 in its redirect URI in OIDC flows
				},
			},
		}
		return nil
	}); err != nil {
		l.Error(err, "Error creating or updating HEADERS Middleware")
		return err
	}
	l.Info("DONE creating Headers traefik middleware...")

	return nil
}

const workbenchConfigShaKey = "workbench.posit.team/configmap-sha"
const workbenchSessionShaKey = "workbench.posit.team/session-sha"
const workbenchSecretShaKey = "workbench.posit.team/secret-sha"
const workbenchTemplateShaKey = "workbench.posit.team/template-sha"

func (r *WorkbenchReconciler) ensureDeployedService(ctx context.Context, req ctrl.Request, w *positcov1beta1.Workbench) (ctrl.Result, error) {
	l := r.GetLogger(ctx).WithValues(
		"event", "ensure-service",
		"product", "workbench",
	)

	// SECRETS
	if w.GetSecretType() == product.SiteSecretAws {
		// deploy SecretProviderClass for app secrets
		secretName := fmt.Sprintf("%s-secret", w.ComponentName())

		allSecrets := map[string]string{
			"dev.lic":               "dev-license",
			"admin_token":           "dev-admin-token",
			"user_token":            "dev-user-token",
			"dev-db-password":       "dev-db-password",
			"dev-chronicle-api-key": "dev-chronicle-api-key",
		}
		kubernetesSecrets := map[string]map[string]string{
			secretName: {
				"dev-db-password": "dev-db-password",
			},
		}

		// conditional secrets

		// snowflake
		if w.Spec.Snowflake.ClientId != "" && w.Spec.Snowflake.AccountId != "" {
			allSecrets["snowflake-client-secret"] = "snowflake-client-secret"
			kubernetesSecrets[secretName]["snowflake-client-secret"] = "snowflake-client-secret"
		}

		// oauth
		if w.Spec.Auth.Type == positcov1beta1.AuthTypeOidc {
			allSecrets["client-secret"] = "dev-client-secret"
			kubernetesSecrets[fmt.Sprintf("%s-client-secret", w.ComponentName())] = map[string]string{
				"client-secret": "client-secret",
			}
		}

		// dsn
		if w.Spec.DsnSecret != "" {
			allSecrets["odbc.ini"] = w.Spec.DsnSecret
		}

		// also ensure there is a kubernetes secret to back the admin token if chronicle needs it.
		if w.Spec.ChronicleSidecarProductApiKeyEnabled {
			kubernetesSecrets[secretName]["dev-chronicle-api-key"] = "dev-chronicle-api-key"
		}

		if targetSpc, err := product.GetSecretProviderClassForAllSecrets(
			w, w.SecretProviderClassName(),
			req.Namespace, w.Spec.Secret.VaultName,
			allSecrets,
			kubernetesSecrets,
		); err != nil {
			return ctrl.Result{}, err
		} else {
			spc := &secretstorev1.SecretProviderClass{
				ObjectMeta: metav1.ObjectMeta{
					Name:      w.SecretProviderClassName(),
					Namespace: req.Namespace,
				},
			}
			if _, err := internal.CreateOrUpdateResource(ctx, r.Client, r.Scheme, l, spc, w, func() error {
				spc.Labels = targetSpc.Labels
				spc.Spec = targetSpc.Spec
				return nil
			}); err != nil {
				l.Error(err, "error provisioning SecretProviderClass for secrets")
				return ctrl.Result{}, err
			}
		}
	}

	// modifications to config based on parameter settings
	configCopy := w.Spec.Config.DeepCopy()
	secretConfigCopy := w.Spec.SecretConfig.DeepCopy()

	// default settings (NOTE: we ignore what the spec puts in here...)
	if configCopy.RServer == nil {
		configCopy.RServer = &positcov1beta1.WorkbenchRServerConfig{}
	}
	configCopy.RServer.MetricsEnabled = 1
	configCopy.RServer.MetricsPort = int(internal.DefaultPortWorkbenchMetrics)

	if w.Spec.OffHostExecution {
		// config changes for off-host execution...
		// TODO: this overwrites whatever is set in the spec... should we converge conflicts?
		configCopy.WorkbenchIniConfig.LauncherKubernetes = &positcov1beta1.WorkbenchLauncherKubernetesConfig{
			KubernetesNamespace: req.Namespace,
			UseTemplating:       1,
			JobExpiryHours:      1,
		}

		// set the server address to a backend path... TODO: use TLS at some point (or make it configurable)
		svcUrl := w.ServiceUrl("http://", req.Namespace)
		if configCopy.WorkbenchSessionIniConfig.WorkbenchNss == nil {
			configCopy.WorkbenchSessionIniConfig.WorkbenchNss = &positcov1beta1.WorkbenchNssConfig{
				ServerAddress: svcUrl,
			}
		} else {
			configCopy.WorkbenchSessionIniConfig.WorkbenchNss.ServerAddress = svcUrl
		}

		configCopy.WorkbenchIniConfig.RServer.LauncherSessionsCallbackAddress = svcUrl
	} else {
		configCopy.WorkbenchIniConfig.RServer.LauncherSessionsCallbackAddress = "http://localhost:" + strconv.Itoa(int(internal.DefaultPortWorkbenchHTTP))
		if configCopy.WorkbenchIniConfig.LauncherLocal == nil {
			configCopy.WorkbenchIniConfig.LauncherLocal = &positcov1beta1.WorkbenchLauncherLocalConfig{
				Unprivileged: 1,
			}
		} else {
			configCopy.WorkbenchIniConfig.LauncherLocal.Unprivileged = 1
		}
	}

	loginData, err := configCopy.GenerateLoginConfigmapData(ctx)
	if err != nil {
		l.Error(err, "Error generating login configmap contents")

		return ctrl.Result{}, err
	}

	loginConfigmap := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      w.LoginConfigmapName(),
			Namespace: req.Namespace,
		},
	}
	if _, err := internal.CreateOrUpdateResource(ctx, r.Client, r.Scheme, l, loginConfigmap, w, func() error {
		loginConfigmap.Labels = w.KubernetesLabels()
		loginConfigmap.Data = loginData
		return nil
	}); err != nil {
		l.Error(err, "Error creating or updating login configmap")

		return ctrl.Result{}, err
	}

	// Create or update HTML ConfigMap for login page if HTML content is provided
	if w.Spec.AuthLoginPageHtml != "" {
		// Validate HTML size
		if len(w.Spec.AuthLoginPageHtml) > positcov1beta1.MaxLoginPageHtmlSize {
			err := fmt.Errorf("authLoginPageHtml content (%d bytes) exceeds maximum size of %d bytes (64KB)",
				len(w.Spec.AuthLoginPageHtml), positcov1beta1.MaxLoginPageHtmlSize)
			l.Error(err, "HTML content too large")
			return ctrl.Result{}, err
		}

		authLoginPageHtmlConfigmap := &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{
				Name:      w.AuthLoginPageHtmlConfigmapName(),
				Namespace: req.Namespace,
			},
		}
		if _, err := internal.CreateOrUpdateResource(ctx, r.Client, r.Scheme, l, authLoginPageHtmlConfigmap, w, func() error {
			authLoginPageHtmlConfigmap.Labels = w.KubernetesLabels()
			authLoginPageHtmlConfigmap.Data = map[string]string{
				"login.html": w.Spec.AuthLoginPageHtml,
			}
			return nil
		}); err != nil {
			l.Error(err, "Error creating or updating HTML configmap")
			return ctrl.Result{}, err
		}
	} else {
		// Cleanup ConfigMap if HTML content is removed from spec
		authLoginPageHtmlConfigmapKey := client.ObjectKey{
			Name:      w.AuthLoginPageHtmlConfigmapName(),
			Namespace: req.Namespace,
		}
		existingConfigmap := &corev1.ConfigMap{}
		if err := internal.BasicDelete(ctx, r, l, authLoginPageHtmlConfigmapKey, existingConfigmap); err != nil {
			if !kerrors.IsNotFound(err) {
				l.Error(err, "Error cleaning up HTML configmap")
				return ctrl.Result{}, err
			}
		}
	}

	if w.Spec.Auth.Type == positcov1beta1.AuthTypeOidc {
		// set up configuration for oauth
		configCopy.WorkbenchIniConfig.RServer.AuthOpenid = 1
		configCopy.WorkbenchIniConfig.RServer.AuthOpenidIssuer = w.Spec.Auth.Issuer
		secretConfigCopy.OpenidClientSecret = &positcov1beta1.WorkbenchOpenidClientSecret{
			ClientId: w.Spec.Auth.ClientId,
		}

		if w.Spec.Auth.UsernameClaim != "" {
			configCopy.WorkbenchIniConfig.RServer.AuthOpenidUsernameClaim = w.Spec.Auth.UsernameClaim
		}

		if len(w.Spec.Auth.Scopes) > 0 {
			configCopy.WorkbenchIniConfig.RServer.AuthOpenidScopes = w.Spec.Auth.Scopes
		}

		// fetch client secret directly... until we can configure this directly via an env var
		if clientSecret, err := product.FetchSecret(ctx, r, req, w.Spec.Secret.Type, w.Spec.Secret.VaultName, "dev-client-secret"); err != nil {
			return ctrl.Result{}, err
		} else {
			secretConfigCopy.OpenidClientSecret.ClientSecret = clientSecret
		}
	} else if w.Spec.Auth.Type == positcov1beta1.AuthTypeSaml {
		if w.Spec.Auth.SamlMetadataUrl == "" {
			return ctrl.Result{}, fmt.Errorf("SAML authentication requires a metadata URL to be specified")
		}

		if configCopy.WorkbenchIniConfig.RServer == nil {
			configCopy.WorkbenchIniConfig.RServer = &positcov1beta1.WorkbenchRServerConfig{}
		}

		configCopy.WorkbenchIniConfig.RServer.AuthSaml = 1
		configCopy.WorkbenchIniConfig.RServer.AuthSamlMetadataUrl = w.Spec.Auth.SamlMetadataUrl

		if w.Spec.Auth.UsernameClaim != "" {
			configCopy.WorkbenchIniConfig.RServer.AuthSamlSpAttributeUsername = w.Spec.Auth.UsernameClaim
		}
	}

	// SUPERVISOR CONFIGMAP
	if w.Spec.NonRoot {
		// set config changes
		// if these are nil... launcher is not in a functional state
		if configCopy.WorkbenchIniConfig.Launcher != nil && configCopy.WorkbenchIniConfig.Launcher.Server != nil {
			configCopy.WorkbenchIniConfig.Launcher.Server.Unprivileged = 1
			// this config file defaults to being generated in a root-only location
			configCopy.WorkbenchIniConfig.Launcher.Server.SecureCookieKeyFile = "/mnt/secure/rstudio/secure-cookie-key"
			configCopy.WorkbenchIniConfig.RServer.SecureCookieKeyFile = "/mnt/secure/rstudio/secure-cookie-key"
		}
		if err := w.InitializeNonRootSupervisorConfig(ctx, configCopy); err != nil {
			l.Error(err, "Error updating config for supervisor")
			return ctrl.Result{}, err
		}
		// NOTE: volumes are defined in the workbenchVolumeFactory
		if supervisorCmData, err := configCopy.GenerateSupervisorConfigmap(ctx); err != nil {
			l.Error(err, "Error generating supervisor configmap contents")
			return ctrl.Result{}, err
		} else {
			supervisorCm := &corev1.ConfigMap{
				ObjectMeta: metav1.ObjectMeta{
					Name:      w.SupervisorConfigmapName(),
					Namespace: req.Namespace,
				},
			}
			if _, err := internal.CreateOrUpdateResource(ctx, r.Client, r.Scheme, l, supervisorCm, w, func() error {
				supervisorCm.Labels = w.KubernetesLabels()
				supervisorCm.Data = supervisorCmData
				return nil
			}); err != nil {
				l.Error(err, "Error creating or updating supervisor configmap")
				return ctrl.Result{}, err
			}
		}
	} else {
		// make sure that the supervisor configmap does not exist...
		supervisorKey := client.ObjectKey{
			Name:      w.SupervisorConfigmapName(),
			Namespace: req.Namespace,
		}
		existingSupervisorCm := &corev1.ConfigMap{}
		if err := internal.BasicDelete(ctx, r, l, supervisorKey, existingSupervisorCm); err != nil {
			if kerrors.IsNotFound(err) {
				// all good! it already does not exist
			} else {
				// unknown error... do not exit... just try again later? (i.e. no big deal if we leave this around for a bit)
				l.Error(err, "Error cleaning up supervisor configmap. Will try again next time")
			}
		}
	}

	// CONFIGMAP
	// - must come after SUPERVISOR CONFIGMAP because options may change when nonRoot is set...

	cmSha := ""
	if cmData, err := configCopy.GenerateConfigmap(); err != nil {
		l.Error(err, "Error generating configmap contents")
		return ctrl.Result{}, err
	} else {
		if tmpCmSha, err := product.ComputeSha256(cmData); err != nil {
			l.Error(err, "Error computing sha256 for configmap")
			return ctrl.Result{}, err
		} else {
			cmSha = tmpCmSha
		}

		configmap := &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{
				Name:      w.ComponentName(),
				Namespace: req.Namespace,
			},
		}
		if _, err := internal.CreateOrUpdateResource(ctx, r.Client, r.Scheme, l, configmap, w, func() error {
			configmap.Labels = w.KubernetesLabels()
			configmap.Data = cmData
			return nil
		}); err != nil {
			l.Error(err, "Error creating or updating configmap")
			return ctrl.Result{}, err
		}
	}

	// SESSION CONFIGMAP

	sessionCmSha := ""
	if sessionCmData, err := configCopy.GenerateSessionConfigmap(); err != nil {
		l.Error(err, "Error generating session configmap contents")
		return ctrl.Result{}, err
	} else {
		if tmpSessionCmSha, err := product.ComputeSha256(sessionCmData); err != nil {
			l.Error(err, "Error computing sha256 for session configmap")
			return ctrl.Result{}, err
		} else {
			sessionCmSha = tmpSessionCmSha
		}

		sessionConfigmap := &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{
				Name:      w.SessionConfigMapName(),
				Namespace: req.Namespace,
			},
		}
		if _, err := internal.CreateOrUpdateResource(ctx, r.Client, r.Scheme, l, sessionConfigmap, w, func() error {
			sessionConfigmap.Labels = w.KubernetesLabels()
			sessionConfigmap.Data = sessionCmData
			return nil
		}); err != nil {
			l.Error(err, "Error creating or updating session configmap")
			return ctrl.Result{}, err
		}
	}

	// SESSION SERVICE ACCOUNT
	saAnnotations := internal.AddIamAnnotation(fmt.Sprintf("%s-ses", w.ShortName()), req.Namespace, w.SiteName(), map[string]string{}, w)
	saName := w.SessionServiceAccountName()
	sessionServiceAccount := &corev1.ServiceAccount{
		ObjectMeta: metav1.ObjectMeta{
			Name:      saName,
			Namespace: req.Namespace,
		},
	}
	if _, err := internal.CreateOrUpdateResource(ctx, r.Client, r.Scheme, l, sessionServiceAccount, w, func() error {
		sessionServiceAccount.Labels = w.KubernetesLabels()
		sessionServiceAccount.Annotations = saAnnotations
		return nil
	}); err != nil {
		return ctrl.Result{}, err
	}

	// SECRET CONFIG
	secretSha := ""
	if secretData, err := secretConfigCopy.GenerateSecretData(); err != nil {
		l.Error(err, "Error generating secret config data")
		return ctrl.Result{}, err
	} else {
		secretName := fmt.Sprintf("%s-config", w.ComponentName())

		if tmpSecretSha, err := product.ComputeSha256(secretData); err != nil {
			l.Error(err, "Error computing sha256 for secret config")
			return ctrl.Result{}, err
		} else {
			secretSha = tmpSecretSha
		}

		secret := &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Name:      secretName,
				Namespace: req.Namespace,
			},
		}
		if _, err := internal.CreateOrUpdateResource(ctx, r.Client, r.Scheme, l, secret, w, func() error {
			secret.Labels = w.KubernetesLabels()
			secret.Immutable = nil
			// Use Data ([]byte) instead of StringData (string) to avoid a spurious
			// diff on every reconcile. StringData is write-only: the API server
			// converts it to Data on create, and returns StringData as nil on read.
			// CreateOrUpdate compares the pre-mutation snapshot (StringData=nil) with
			// the post-mutation object (StringData set), always seeing a diff.
			secret.Data = make(map[string][]byte, len(secretData))
			for k, v := range secretData {
				secret.Data[k] = []byte(v)
			}
			secret.Type = "Opaque"
			return nil
		}); err != nil {
			l.Error(err, "Error creating or updating secret config")
			return ctrl.Result{}, err
		}
	}

	// TEMPLATES

	templateSha := ""
	if w.Spec.OffHostExecution {
		templateData := map[string]string{
			"job.tpl":                            templates.DumpJobTpl(),
			"service.tpl":                        templates.DumpServiceTpl(),
			"rstudio-library-templates-data.tpl": w.SessionConfigTemplateData(l, configCopy),
		}

		if tmpTemplateSha, err := product.ComputeSha256(templateData); err != nil {
			l.Error(err, "Error computing sha256 for template configmap")
			return ctrl.Result{}, err
		} else {
			templateSha = tmpTemplateSha
		}

		templatesConfigmap := &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{
				Name:      w.TemplateConfigMapName(),
				Namespace: req.Namespace,
			},
		}
		if _, err := internal.CreateOrUpdateResource(ctx, r.Client, r.Scheme, l, templatesConfigmap, w, func() error {
			templatesConfigmap.Labels = w.KubernetesLabels()
			templatesConfigmap.Data = templateData
			return nil
		}); err != nil {
			return ctrl.Result{}, err
		}
	}

	// SERVICE ACCOUNT & RBAC ...

	// TODO: there may be a time that you want to just generate a service account, even if Workbench is on-host execution...
	if w.Spec.OffHostExecution {
		if err := internal.GenerateRbac(ctx, r.Client, r.Scheme, req, w); err != nil {
			l.Error(err, "Error generating service account and rbac")
			return ctrl.Result{}, err
		}
	}

	// VOLUME CLAIM

	// TODO: note that if you change Volume.Create to false, we will just ignore it forever...
	if w.Spec.Volume != nil && w.Spec.Volume.Create {
		if pvc, err := product.DefinePvc(w, req, w.ComponentName(), w.Spec.Volume, defaultWorkbenchVolumeSize); err != nil {
			l.Error(err, "error defining PVC", "pvc", pvc.Name)
			return ctrl.Result{}, err
		} else {
			// TODO: handle volume size changes...?
			// TODO: beware... some updates are invalid and will cause crash-loop forever
			//   everything is immutable in a PVC except for the storage request
			pvcKey := client.ObjectKey{Name: w.ComponentName(), Namespace: req.Namespace}
			if err := internal.PvcCreateOrUpdate(ctx, r, l, pvcKey, &corev1.PersistentVolumeClaim{}, pvc); err != nil {
				return ctrl.Result{}, err
			} else {
				l.Info("successfully created or updated PVC", "pvc", pvc.Name)
			}
		}
	}

	// SHARED STORAGE VOLUME CLAIM (for load balancing)
	// Create a shared storage PVC when load balancing is enabled
	if w.Spec.Config.RServer != nil && w.Spec.Config.RServer.LoadBalancingEnabled == 1 {
		sharedStoragePVCName := fmt.Sprintf("%s-shared-storage", w.ComponentName())
		// The site controller creates PVs with different storage class names:
		// - For NFS: {pv-name}-nfs
		// - For FSX: {pv-name} (no suffix)
		// Since NFS is more common and the PV is already created with -nfs suffix,
		// we'll use that format
		sharedStorageStorageClassName := fmt.Sprintf("%s-nfs", sharedStoragePVCName)
		sharedStorageVolumeSpec := &product.VolumeSpec{
			Create: true,
			Size:   "10Gi",
			AccessModes: []string{
				"ReadWriteMany", // RWX mode for shared storage
			},
			StorageClassName: sharedStorageStorageClassName,
			VolumeName:       sharedStoragePVCName, // This binds to the PV with the same name
		}

		if pvc, err := product.DefinePvc(w, req, sharedStoragePVCName, sharedStorageVolumeSpec, resource.MustParse("10Gi")); err != nil {
			l.Error(err, "error defining shared storage PVC", "pvc", sharedStoragePVCName)
			return ctrl.Result{}, err
		} else {
			localKey := client.ObjectKey{Name: pvc.Name, Namespace: req.Namespace}
			if err := internal.PvcCreateOrUpdate(ctx, r, l, localKey, &corev1.PersistentVolumeClaim{}, pvc); err != nil {
				return ctrl.Result{}, err
			} else {
				l.Info("successfully created or updated shared storage PVC", "pvc", pvc.Name)
			}
		}
	}

	// create the volumes that will be referenced by the VolumeFactory later...
	for _, v := range w.Spec.AdditionalVolumes {
		if v.Create {
			// create the PVC
			if pvc, err := product.DefinePvc(w, req, v.PvcName, &v, resource.MustParse("10Gi")); err != nil {
				l.Error(err, "error defining PVC", "pvc", pvc.Name)
				return ctrl.Result{}, err
			} else {
				localKey := client.ObjectKey{Name: pvc.Name, Namespace: req.Namespace}
				if err := internal.PvcCreateOrUpdate(ctx, r, l, localKey, &corev1.PersistentVolumeClaim{}, pvc); err != nil {
					return ctrl.Result{}, err
				} else {
					l.Info("successfully created or updated PVC", "pvc", pvc.Name)
				}
			}
		}
	}

	// SCIM TOKEN

	scimTokenSecretName, err := r.reconcileSCIMToken(ctx, req, w)
	if err != nil {
		l.Error(err, "error reconciling SCIM token")
		return ctrl.Result{}, err
	}

	// DEPLOYMENT

	var pullSecrets []corev1.LocalObjectReference
	for _, s := range w.Spec.ImagePullSecrets {
		pullSecrets = append(pullSecrets, corev1.LocalObjectReference{Name: s})
	}

	maybeServiceAccountName := ""
	if w.Spec.OffHostExecution {
		maybeServiceAccountName = w.ComponentName()
	}

	workbenchVolumeFactory := w.CreateVolumeFactory(configCopy)
	workbenchSecretVolumeFactory := w.CreateSecretVolumeFactory()

	var chronicleSeededEnv []corev1.EnvVar
	if w.Spec.ChronicleSidecarProductApiKeyEnabled {
		chronicleSeededEnv = []corev1.EnvVar{
			{Name: "CHRONICLE_WORKBENCH_APIKEY", ValueFrom: &corev1.EnvVarSource{
				SecretKeyRef: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: fmt.Sprintf("%s-secret", w.ComponentName())},
					Key:                  "dev-chronicle-api-key",
					Optional:             ptr.To(true),
				},
			}},
		}
	}

	chronicleFactory := product.CreateChronicleWorkbenchVolumeFactory(w, chronicleSeededEnv)

	warnProbes(l, w.Spec.Probes)
	startupProbe, readinessProbe, livenessProbe := resolveProbes(w.Spec.Probes, workbenchReadinessProbePath(w),
		httpProbe(workbenchReadinessProbePath(w), 3, defaultReadinessProbeTimeoutSeconds, defaultReadinessProbePeriodSeconds, 3), nil)

	deployment := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      w.ComponentName(),
			Namespace: req.Namespace,
		},
	}
	// TODO: deployment will _definitely_ need custom CreateOrUpdate work at some point
	//   i.e. to handle version upgrades, etc. We could add an Updater() callback, or a
	//   CustomComparator... or just decide to inline the logic
	if _, err := internal.CreateOrUpdateResource(ctx, r.Client, r.Scheme, l, deployment, w, func() error {
		deployment.Labels = w.KubernetesLabels()
		deployment.Spec = appsv1.DeploymentSpec{
			Replicas: ptr.To(int32(product.PassDefaultReplicas(w.Spec.Replicas, 1))),
			Selector: &metav1.LabelSelector{
				MatchLabels: w.SelectorLabels(),
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: w.KubernetesLabels(),
					Annotations: map[string]string{
						// TODO: this is a hack to get config changes to trigger a new deployment (for now)
						//   In the future, we could use our own mechanism and decide whether to restart or SIGHUP the service...
						workbenchConfigShaKey:   cmSha,
						workbenchSessionShaKey:  sessionCmSha,
						workbenchSecretShaKey:   secretSha,
						workbenchTemplateShaKey: templateSha,
					},
				},
				Spec: corev1.PodSpec{
					EnableServiceLinks:           ptr.To(false),
					NodeSelector:                 w.Spec.NodeSelector,
					TopologySpreadConstraints:    positcov1beta1.ComponentSpecTopologySpreadConstraints(w.Spec.TopologySpreadConstraints, w, true),
					ImagePullSecrets:             pullSecrets,
					ServiceAccountName:           maybeServiceAccountName,
					AutomountServiceAccountToken: ptr.To(true),
					InitContainers:               r.buildWorkbenchInitContainers(w),
					Containers: product.ConcatLists(
						[]corev1.Container{
							{
								Name:            "workbench",
								Image:           w.Spec.Image,
								ImagePullPolicy: w.Spec.ImagePullPolicy,
								Env: product.ConcatLists(
									workbenchVolumeFactory.EnvVars(),
									workbenchSecretVolumeFactory.EnvVars(),
									chronicleFactory.EnvVars(),
									product.StringMapToEnvVars(w.Spec.AddEnv),
									r.buildSCIMTokenEnvVars(w, scimTokenSecretName),
									[]corev1.EnvVar{
										{
											Name:  "LAUNCHER_INSTANCE_ID",
											Value: w.ComponentName(),
										},
									},
									w.Spec.EnvVars,
								),
								Command: []string{"supervisord"},
								Args:    []string{},
								Ports: []corev1.ContainerPort{
									internal.DefaultPortWorkbenchHTTP.ContainerPort("http"),
									internal.DefaultPortWorkbenchMetrics.ContainerPort("metrics"),
								},
								SecurityContext: &corev1.SecurityContext{
									//RunAsUser:                ptr.To(int64(0)),
									RunAsNonRoot:             ptr.To(false),
									AllowPrivilegeEscalation: ptr.To(true),
									Capabilities:             &corev1.Capabilities{
										// Drop: []corev1.Capability{"ALL"},
									},
									//SeccompProfile: &corev1.SeccompProfile{
									// Type: "RuntimeDefault",
									//},
								},
								VolumeMounts: product.ConcatLists(
									workbenchVolumeFactory.VolumeMounts(),
									workbenchSecretVolumeFactory.VolumeMounts(),
									chronicleFactory.VolumeMounts(),
									r.buildLoadBalancerVolumeMounts(w),
									r.buildSCIMTokenVolumeMounts(w, scimTokenSecretName),
									buildPositronVolumeMounts(w),
								),
								Resources:      ptr.Deref(w.Spec.Resources, workbenchDefaultResources),
								StartupProbe:   startupProbe,
								ReadinessProbe: readinessProbe,
								LivenessProbe:  livenessProbe,
							},
						},
						chronicleFactory.Sidecars(),
					),
					Affinity: &corev1.Affinity{
						PodAntiAffinity: positcov1beta1.ComponentSpecPodAntiAffinity(w, req.Namespace),
					},
					SecurityContext: &corev1.PodSecurityContext{
						//FSGroup: ptr.To(int64(999)),
					},
					Tolerations: w.Spec.Tolerations,
					Volumes: product.ConcatLists(
						workbenchVolumeFactory.Volumes(),
						workbenchSecretVolumeFactory.Volumes(),
						chronicleFactory.Volumes(),
						r.buildLoadBalancerVolumes(w),
						r.buildSCIMTokenVolumes(w, scimTokenSecretName),
						buildPositronVolumes(w),
					),
				},
			},
		}
		if w.Spec.Sleep {
			deployment.Spec.Template.Spec.Containers[0].Command = []string{"sleep"}
			deployment.Spec.Template.Spec.Containers[0].Args = []string{"infinity"}
		}
		return nil
	}); err != nil {
		return ctrl.Result{}, err
	}

	// SERVICE

	service := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:      w.ComponentName(),
			Namespace: req.Namespace,
		},
	}
	if _, err := internal.CreateOrUpdateResource(ctx, r.Client, r.Scheme, l, service, w, func() error {
		service.Labels = w.KubernetesLabels()
		service.Annotations = internal.TraefikStickyServiceAnnotations(w)
		service.Spec = corev1.ServiceSpec{
			Ports: []corev1.ServicePort{
				{
					Name:     "http",
					Protocol: corev1.ProtocolTCP,
					Port:     80,
					TargetPort: intstr.IntOrString{
						Type:   1,
						StrVal: "http",
					},
				},
			},
			Selector:                 w.KubernetesLabels(),
			Type:                     "ClusterIP",
			PublishNotReadyAddresses: false,
		}
		return nil
	}); err != nil {
		return ctrl.Result{}, err
	}

	// TRAEFIK MIDDLEWARES

	if err := r.deployTraefikMiddlewares(ctx, req, w); err != nil {
		l.Error(err, "Error deploying traefik middlewares")
		return ctrl.Result{}, err
	}

	// INGRESS
	annotations := map[string]string{}
	traefikMiddlewares := internal.BuildTraefikMiddlewareAnnotation(
		req.Namespace,
		r.ForwardMiddleware(w),
		r.CspMiddleware(w),
		r.HeadersMiddleware(w),
	)
	annotations[internal.TraefikMiddlewaresKey] = traefikMiddlewares

	// add spec annotations and append traefik middlewares
	for k, v := range w.Spec.IngressAnnotations {
		if k == internal.TraefikMiddlewaresKey {
			traefikMiddlewares = fmt.Sprintf("%s,%s", v, traefikMiddlewares)
			v = traefikMiddlewares
		}
		annotations[k] = v
	}

	ingress := &networkingv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{
			Name:      w.ComponentName(),
			Namespace: req.Namespace,
		},
	}
	if _, err := internal.CreateOrUpdateResource(ctx, r.Client, r.Scheme, l, ingress, w, func() error {
		ingress.Labels = w.KubernetesLabels()
		ingress.Annotations = annotations
		ingress.Spec = networkingv1.IngressSpec{
			// IngressClass set below
			// TODO: TLS configuration, perhaps
			TLS: nil,
			Rules: []networkingv1.IngressRule{
				{
					Host: w.Spec.Url,
					IngressRuleValue: networkingv1.IngressRuleValue{
						HTTP: &networkingv1.HTTPIngressRuleValue{
							Paths: []networkingv1.HTTPIngressPath{
								{
									Path:     "/",
									PathType: ptr.To(networkingv1.PathTypePrefix),
									Backend: networkingv1.IngressBackend{
										Service: &networkingv1.IngressServiceBackend{
											Name: w.ComponentName(),
											Port: networkingv1.ServiceBackendPort{
												Name: "http",
											},
										},
										Resource: nil,
									},
								},
							},
						},
					},
				},
			},
		}
		// only define the ingressClassName if it is specified on the site
		if w.Spec.IngressClass != "" {
			ingress.Spec.IngressClassName = &w.Spec.IngressClass
		}
		return nil
	}); err != nil {
		return ctrl.Result{}, err
	}

	// POD DISRUPTION BUDGET for server pods
	serverPdb := product.DefineDisruptionBudget(w, req, ptr.To(product.DetermineMinAvailableReplicas(w.Spec.Replicas)), nil)
	if err := CreateOrUpdateDisruptionBudget(ctx, r.Client, r.Scheme, w, serverPdb); err != nil {
		return ctrl.Result{}, err
	}

	// POD DISRUPTION BUDGET for session pods (prevents eviction during node drains)
	sessionPdb := product.DefineSessionDisruptionBudget(w, req)
	if err := CreateOrUpdateDisruptionBudget(ctx, r.Client, r.Scheme, w, sessionPdb); err != nil {
		return ctrl.Result{}, err
	}

	return ctrl.Result{}, nil
}

func (r *WorkbenchReconciler) CleanupWorkbench(ctx context.Context, req ctrl.Request, w *positcov1beta1.Workbench) (ctrl.Result, error) {
	if err := r.cleanupDeployedService(ctx, req, w); err != nil {
		return ctrl.Result{}, err
	}
	if err := db.CleanupDatabase(ctx, r, req, w.ComponentName()); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{}, nil
}

// deleteServingResources removes Ingress, Service, and Deployment for Workbench.
// Called by both suspendDeployedService (data preserved) and cleanupDeployedService (full teardown).
func (r *WorkbenchReconciler) deleteServingResources(ctx context.Context, req ctrl.Request, w *positcov1beta1.Workbench, l logr.Logger) error {
	key := client.ObjectKey{Name: w.ComponentName(), Namespace: req.Namespace}

	return internal.BatchDelete(ctx, r, l, key,
		&networkingv1.Ingress{},
		&corev1.Service{},
		&appsv1.Deployment{},
	)
}

// suspendDeployedService removes serving resources (Deployment, Service, Ingress)
// while preserving data resources (PVC, database, secrets) when Workbench is suspended.
func (r *WorkbenchReconciler) suspendDeployedService(ctx context.Context, req ctrl.Request, w *positcov1beta1.Workbench) (ctrl.Result, error) {
	l := r.GetLogger(ctx).WithValues("event", "suspend-service", "product", "workbench")

	if err := r.deleteServingResources(ctx, req, w, l); err != nil {
		return ctrl.Result{}, err
	}

	l.Info("Workbench serving resources suspended")
	return ctrl.Result{}, nil
}

func (r *WorkbenchReconciler) cleanupDeployedService(ctx context.Context, req ctrl.Request, w *positcov1beta1.Workbench) error {
	l := r.GetLogger(ctx).WithValues(
		"event", "cleanup-service",
		"product", "workbench",
	)

	if err := r.deleteServingResources(ctx, req, w, l); err != nil {
		return err
	}

	key := client.ObjectKey{Name: w.ComponentName(), Namespace: req.Namespace}

	// PVCS
	// Main volume
	if err := internal.BasicDelete(ctx, r, l, key, &corev1.PersistentVolumeClaim{}); err != nil {
		return err
	}

	// Shared storage PVC (if load balancing is enabled)
	sharedStorageKey := client.ObjectKey{
		Name:      fmt.Sprintf("%s-shared-storage", w.ComponentName()),
		Namespace: req.Namespace,
	}
	if err := internal.BasicDelete(ctx, r, l, sharedStorageKey, &corev1.PersistentVolumeClaim{}); err != nil {
		return err
	}

	// Additional volumes
	for _, v := range w.Spec.AdditionalVolumes {
		additionalKey := client.ObjectKey{
			Name:      v.PvcName,
			Namespace: req.Namespace,
		}
		if err := internal.BasicDelete(ctx, r, l, additionalKey, &corev1.PersistentVolumeClaim{}); err != nil {
			return err
		}
	}

	// SERVICE ACCOUNTS
	// Main service account (for off-host execution)
	if err := internal.BasicDelete(ctx, r, l, key, &corev1.ServiceAccount{}); err != nil {
		return err
	}

	// Session service account
	sessionSaKey := client.ObjectKey{
		Name:      w.SessionServiceAccountName(),
		Namespace: req.Namespace,
	}
	if err := internal.BasicDelete(ctx, r, l, sessionSaKey, &corev1.ServiceAccount{}); err != nil {
		return err
	}

	// RBAC (Role and RoleBinding for off-host execution)
	if err := internal.BasicDelete(ctx, r, l, key, &rbacv1.Role{}); err != nil {
		return err
	}

	if err := internal.BasicDelete(ctx, r, l, key, &rbacv1.RoleBinding{}); err != nil {
		return err
	}

	// CONFIGMAPS
	if err := internal.BasicDelete(ctx, r, l, key, &corev1.ConfigMap{}); err != nil {
		return err
	}

	loginCmKey := client.ObjectKey{
		Name:      w.LoginConfigmapName(),
		Namespace: req.Namespace,
	}
	if err := internal.BasicDelete(ctx, r, l, loginCmKey, &corev1.ConfigMap{}); err != nil {
		return err
	}

	sessionCmKey := client.ObjectKey{
		Name:      w.SessionConfigMapName(),
		Namespace: req.Namespace,
	}
	if err := internal.BasicDelete(ctx, r, l, sessionCmKey, &corev1.ConfigMap{}); err != nil {
		return err
	}

	supervisorCmKey := client.ObjectKey{
		Name:      w.SupervisorConfigmapName(),
		Namespace: req.Namespace,
	}
	if err := internal.BasicDelete(ctx, r, l, supervisorCmKey, &corev1.ConfigMap{}); err != nil {
		return err
	}

	templateCmKey := client.ObjectKey{
		Name:      w.TemplateConfigMapName(),
		Namespace: req.Namespace,
	}
	if err := internal.BasicDelete(ctx, r, l, templateCmKey, &corev1.ConfigMap{}); err != nil {
		return err
	}

	authLoginHtmlCmKey := client.ObjectKey{
		Name:      w.AuthLoginPageHtmlConfigmapName(),
		Namespace: req.Namespace,
	}
	if err := internal.BasicDelete(ctx, r, l, authLoginHtmlCmKey, &corev1.ConfigMap{}); err != nil {
		return err
	}

	// SECRETS
	secretConfigKey := client.ObjectKey{
		Name:      fmt.Sprintf("%s-config", w.ComponentName()),
		Namespace: req.Namespace,
	}
	if err := internal.BasicDelete(ctx, r, l, secretConfigKey, &corev1.Secret{}); err != nil {
		return err
	}

	// Database password secret (created by EnsureDatabaseExists)
	if err := db.CleanupDatabasePasswordSecret(ctx, r, req, w.ComponentName()); err != nil {
		return err
	}

	// TRAEFIK MIDDLEWARES
	cspMiddlewareKey := client.ObjectKey{
		Name:      r.CspMiddleware(w),
		Namespace: req.Namespace,
	}
	if err := internal.BasicDelete(ctx, r, l, cspMiddlewareKey, &v1alpha1.Middleware{}); err != nil {
		return err
	}

	forwardMiddlewareKey := client.ObjectKey{
		Name:      r.ForwardMiddleware(w),
		Namespace: req.Namespace,
	}
	if err := internal.BasicDelete(ctx, r, l, forwardMiddlewareKey, &v1alpha1.Middleware{}); err != nil {
		return err
	}

	headersMiddlewareKey := client.ObjectKey{
		Name:      r.HeadersMiddleware(w),
		Namespace: req.Namespace,
	}
	if err := internal.BasicDelete(ctx, r, l, headersMiddlewareKey, &v1alpha1.Middleware{}); err != nil {
		return err
	}

	// SECRET PROVIDER CLASS
	spcKey := client.ObjectKey{
		Name:      w.SecretProviderClassName(),
		Namespace: req.Namespace,
	}
	if err := internal.BasicDelete(ctx, r, l, spcKey, &secretstorev1.SecretProviderClass{}); err != nil {
		return err
	}

	l.Info("Workbench service cleanup complete")
	return nil
}

// loadBalancerVolumeName is the name of the emptyDir volume used for the load-balancer config
const loadBalancerVolumeName = "load-balancer-config"

// loadBalancerMountPath is where the load-balancer config is mounted in the container
const loadBalancerMountPath = "/mnt/load-balancer"

// isLoadBalancingEnabled returns true if load balancing is enabled for the workbench
func (r *WorkbenchReconciler) isLoadBalancingEnabled(w *positcov1beta1.Workbench) bool {
	return w.Spec.Config.RServer != nil && w.Spec.Config.RServer.LoadBalancingEnabled == 1
}

// buildWorkbenchInitContainers returns init containers for the workbench deployment:
// load-balancer-init when load balancing is enabled (writes the load-balancer file
// with the pod's IP address), and positron-init when a Positron version is pinned.
func (r *WorkbenchReconciler) buildWorkbenchInitContainers(w *positcov1beta1.Workbench) []corev1.Container {
	return product.ConcatLists(r.buildLoadBalancerInitContainers(w), buildPositronInitContainers(w))
}

const positronVolumeName = "positron-server"

// pinnedPositron returns the pinned Positron image and version from the
// launcher-positron-init-container-* rserver.conf keys, or empty strings when
// no version is pinned. A user-set positron.conf `exe` doesn't suppress the
// pin: session pods still get the pinned build too, matching the Helm chart.
func pinnedPositron(w *positcov1beta1.Workbench) (image, version string) {
	rs := w.Spec.Config.RServer
	if rs == nil || ptr.Deref(rs.LauncherPositronInitContainerEnabled, 0) != 1 {
		return "", ""
	}
	version = ptr.Deref(rs.LauncherPositronInitContainerImageTag, "")
	if version == "" {
		return "", ""
	}
	return cmp.Or(ptr.Deref(rs.LauncherPositronInitContainerImageName, ""), "posit/workbench-positron-init"), version
}

// buildPositronInitContainers delivers the pinned Positron build to the server
// pod so nginx serves client assets matching the sessions' build. Mirrors the
// rstudio/helm chart's positron-init container.
func buildPositronInitContainers(w *positcov1beta1.Workbench) []corev1.Container {
	image, version := pinnedPositron(w)
	if version == "" {
		return nil
	}
	return []corev1.Container{{
		Name:         "positron-init",
		Image:        image + ":" + version,
		Env:          []corev1.EnvVar{{Name: "PWB_POSITRON_TARGET", Value: "positron,positron-docs"}},
		VolumeMounts: []corev1.VolumeMount{{Name: positronVolumeName, MountPath: "/mnt/init"}},
	}}
}

// buildPositronVolumeMounts mounts the pinned Positron build where
// derivePositronExe points positron.conf `exe`.
func buildPositronVolumeMounts(w *positcov1beta1.Workbench) []corev1.VolumeMount {
	if _, version := pinnedPositron(w); version != "" {
		return []corev1.VolumeMount{{
			Name:      positronVolumeName,
			MountPath: "/usr/lib/rstudio-server/bin/positron-server/" + version,
		}}
	}
	return nil
}

func buildPositronVolumes(w *positcov1beta1.Workbench) []corev1.Volume {
	if _, version := pinnedPositron(w); version != "" {
		return []corev1.Volume{{
			Name:         positronVolumeName,
			VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}},
		}}
	}
	return nil
}

func (r *WorkbenchReconciler) buildLoadBalancerInitContainers(w *positcov1beta1.Workbench) []corev1.Container {
	if !r.isLoadBalancingEnabled(w) {
		return nil
	}

	// The load-balancer file tells Workbench how to register with the load balancer.
	// - delete-node-on-exit=1: Clean up this node's registration when the pod terminates
	// - www-host-name: The IP address other nodes should use to contact this instance
	//
	// This matches the behavior of the RStudio Helm chart's prestart-workbench.bash script.
	// See: https://github.com/rstudio/helm/blob/main/charts/rstudio-workbench/prestart-workbench.bash
	initScript := `mkdir -p /mnt/load-balancer/rstudio && echo -e "delete-node-on-exit=1\nwww-host-name=$(hostname -i)" > /mnt/load-balancer/rstudio/load-balancer`

	return []corev1.Container{
		{
			Name:    "load-balancer-init",
			Image:   "busybox:1.36",
			Command: []string{"/bin/sh", "-c"},
			Args:    []string{initScript},
			VolumeMounts: []corev1.VolumeMount{
				{
					Name:      loadBalancerVolumeName,
					MountPath: loadBalancerMountPath,
				},
			},
		},
	}
}

// buildLoadBalancerVolumeMounts returns volume mounts for the load-balancer config.
// Returns an empty slice if load balancing is not enabled.
func (r *WorkbenchReconciler) buildLoadBalancerVolumeMounts(w *positcov1beta1.Workbench) []corev1.VolumeMount {
	if !r.isLoadBalancingEnabled(w) {
		return nil
	}

	return []corev1.VolumeMount{
		{
			Name:      loadBalancerVolumeName,
			MountPath: loadBalancerMountPath,
		},
	}
}

// buildLoadBalancerVolumes returns the volumes needed for load-balancer configuration.
// Returns an empty slice if load balancing is not enabled.
func (r *WorkbenchReconciler) buildLoadBalancerVolumes(w *positcov1beta1.Workbench) []corev1.Volume {
	if !r.isLoadBalancingEnabled(w) {
		return nil
	}

	return []corev1.Volume{
		{
			Name: loadBalancerVolumeName,
			VolumeSource: corev1.VolumeSource{
				EmptyDir: &corev1.EmptyDirVolumeSource{},
			},
		},
	}
}

// reconcileSCIMToken ensures the SCIM bearer token secret exists and returns its name.
// Returns ("", nil) if SCIM is not enabled.
// If TokenSecretName is set, that secret is used as-is.
// Otherwise, a managed secret named "<workbench-name>-scim-token" is created (or reused
// if it already exists — the token is never rotated automatically).
func (r *WorkbenchReconciler) reconcileSCIMToken(ctx context.Context, req ctrl.Request, w *positcov1beta1.Workbench) (string, error) {
	if !scimEnabled(w) {
		return "", nil
	}

	l := r.GetLogger(ctx).WithValues("event", "reconcile-scim-token")

	// Warn if SSO is not configured — SCIM requires OIDC or SAML.
	if w.Spec.Auth.Type != positcov1beta1.AuthTypeOidc && w.Spec.Auth.Type != positcov1beta1.AuthTypeSaml {
		l.Info("WARNING: SCIM is enabled but SSO (OIDC or SAML) is not configured; SCIM endpoint may not function correctly")
	}

	// BYO mode: user supplied their own secret
	if w.Spec.SCIM.TokenSecretName != "" {
		byoSecret := &corev1.Secret{}
		if err := r.Get(ctx, client.ObjectKey{Name: w.Spec.SCIM.TokenSecretName, Namespace: req.Namespace}, byoSecret); err != nil {
			return "", fmt.Errorf("BYO SCIM token secret %q not found: %w", w.Spec.SCIM.TokenSecretName, err)
		}
		if _, ok := byoSecret.Data["token"]; !ok {
			return "", fmt.Errorf("BYO SCIM token secret %q is missing required key \"token\"", w.Spec.SCIM.TokenSecretName)
		}
		l.Info("using BYO SCIM token secret", "secretName", w.Spec.SCIM.TokenSecretName)
		return w.Spec.SCIM.TokenSecretName, nil
	}

	// Managed mode: use <workbench-name>-scim-token
	managedSecretName := fmt.Sprintf("%s-scim-token", w.ComponentName())

	existing := &corev1.Secret{}
	err := r.Get(ctx, client.ObjectKey{Name: managedSecretName, Namespace: req.Namespace}, existing)
	if err == nil {
		// Secret already exists; reuse it without rotation.
		l.Info("SCIM token secret already exists, reusing", "secretName", managedSecretName)
		return managedSecretName, nil
	}
	if !kerrors.IsNotFound(err) {
		return "", fmt.Errorf("error checking for SCIM token secret %q: %w", managedSecretName, err)
	}

	// Secret does not exist — generate a new token and create the secret.
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		return "", fmt.Errorf("error generating SCIM token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(tokenBytes)

	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      managedSecretName,
			Namespace: req.Namespace,
			Labels: map[string]string{
				positcov1beta1.ManagedByLabelKey: positcov1beta1.ManagedByLabelValue,
			},
			OwnerReferences: w.OwnerReferencesForChildren(),
		},
		StringData: map[string]string{
			"token": token,
		},
	}
	if err := r.Create(ctx, secret); err != nil {
		if kerrors.IsAlreadyExists(err) {
			l.Info("SCIM token secret was created concurrently, reusing", "secretName", managedSecretName)
			return managedSecretName, nil
		}
		return "", fmt.Errorf("error creating SCIM token secret %q: %w", managedSecretName, err)
	}

	l.Info("created managed SCIM token secret", "secretName", managedSecretName)
	return managedSecretName, nil
}

func scimEnabled(w *positcov1beta1.Workbench) bool {
	return w.Spec.SCIM != nil && w.Spec.SCIM.Enabled
}

// buildSCIMTokenEnvVars returns the env var that points Workbench at the SCIM token file, or nil if SCIM is not enabled.
// Workbench locates the SCIM token exclusively via WORKBENCH_USER_SERVICE_AUTH_TOKEN_PATH — there is no hardcoded default.
func (r *WorkbenchReconciler) buildSCIMTokenEnvVars(w *positcov1beta1.Workbench, secretName string) []corev1.EnvVar {
	if !scimEnabled(w) || secretName == "" {
		return nil
	}
	return []corev1.EnvVar{
		{
			Name:  "WORKBENCH_USER_SERVICE_AUTH_TOKEN_PATH",
			Value: "/etc/rstudio/scim-token",
		},
	}
}

// buildSCIMTokenVolumeMounts returns the VolumeMount for the SCIM token file, or nil if SCIM is not enabled.
func (r *WorkbenchReconciler) buildSCIMTokenVolumeMounts(w *positcov1beta1.Workbench, secretName string) []corev1.VolumeMount {
	if !scimEnabled(w) || secretName == "" {
		return nil
	}
	return []corev1.VolumeMount{
		{
			Name:      "scim-token",
			MountPath: "/etc/rstudio/scim-token",
			SubPath:   "scim-token",
			ReadOnly:  true,
		},
	}
}

// buildSCIMTokenVolumes returns the Volume for the SCIM token secret, or nil if SCIM is not enabled.
func (r *WorkbenchReconciler) buildSCIMTokenVolumes(w *positcov1beta1.Workbench, secretName string) []corev1.Volume {
	if !scimEnabled(w) || secretName == "" {
		return nil
	}
	return []corev1.Volume{
		{
			Name: "scim-token",
			VolumeSource: corev1.VolumeSource{
				Secret: &corev1.SecretVolumeSource{
					SecretName: secretName,
					Items: []corev1.KeyToPath{
						{
							Key:  "token",
							Path: "scim-token",
						},
					},
				},
			},
		},
	}
}
