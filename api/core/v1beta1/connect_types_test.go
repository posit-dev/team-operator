package v1beta1

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/posit-dev/team-operator/api/product"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
	corev1 "k8s.io/api/core/v1"
	v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	v12 "sigs.k8s.io/secrets-store-csi-driver/apis/v1"
)

func checkCMVolume(t *testing.T, vol corev1.Volume, name, configMap string) {
	assert.Equal(t, name, vol.Name)
	assert.Equal(t, configMap, vol.ConfigMap.Name)
	assert.Equal(t, configMap, vol.ConfigMap.LocalObjectReference.Name)
}

func checkCsiVolume(t *testing.T, vol corev1.Volume, name, driver, key, value string, readOnly bool) {
	assert.Equal(t, name, vol.Name)
	assert.NotNil(t, vol.CSI)
	assert.Equal(t, driver, vol.CSI.Driver)
	assert.Equal(t, readOnly, *vol.CSI.ReadOnly)
	assert.Equal(t, value, vol.CSI.VolumeAttributes[key])
}

func checkEmptyVolume(t *testing.T, vol corev1.Volume, name string) {
	assert.Equal(t, name, vol.Name)
	assert.Nil(t, vol.ConfigMap)
	assert.Nil(t, vol.Secret)
	assert.Nil(t, vol.CSI)
	assert.NotNil(t, vol.EmptyDir)
}

func checkSecretVolume(t *testing.T, vol corev1.Volume, name, secretName, secretKey, secretPath string) {
	assert.Equal(t, name, vol.Name)
	assert.NotNil(t, vol.Secret)
	assert.Equal(t, secretName, vol.Secret.SecretName)

	// just a single item covered presently...
	assert.Len(t, vol.Secret.Items, 1)
	assert.Equal(t, secretKey, vol.Secret.Items[0].Key)
	assert.Equal(t, secretPath, vol.Secret.Items[0].Path)

	// TODO: defaultMode...
}

func checkVolumeMount(t *testing.T, vm corev1.VolumeMount, name, mountPath, subPath string, readOnly bool) {
	assert.Equal(t, mountPath, vm.MountPath)
	assert.Equal(t, subPath, vm.SubPath)
	assert.Equal(t, name, vm.Name)
	assert.Equal(t, readOnly, vm.ReadOnly)
}

func checkEnvVar(t *testing.T, e corev1.EnvVar, name, value string) {
	assert.Equal(t, name, e.Name)
	assert.Equal(t, value, e.Value)
	assert.Nil(t, e.ValueFrom)
}
func checkEnvVarFromSecret(t *testing.T, e corev1.EnvVar, name, secretName, secretKey string) {
	assert.Equal(t, name, e.Name)
	assert.NotNil(t, e.ValueFrom)
	assert.NotNil(t, e.ValueFrom.SecretKeyRef)
	assert.Equal(t, secretName, e.ValueFrom.SecretKeyRef.LocalObjectReference.Name)
	assert.Equal(t, secretKey, e.ValueFrom.SecretKeyRef.Key)
}
func TestCreateVolumeFactory_Basic(t *testing.T) {
	con := &Connect{
		ObjectMeta: v1.ObjectMeta{
			Name:      "test",
			Namespace: "posit-team",
		},
	}
	conf := &ConnectConfig{}

	v := con.CreateVolumeFactory(conf)

	vols := v.Volumes()
	fmt.Printf("Vols: %+v\n", vols)
	assert.Len(t, vols, 1)
	checkCMVolume(t, vols[0], "config-volume", "test-connect")

	volMounts := v.VolumeMounts()
	fmt.Printf("VolMounts: %+v\n", volMounts)
	assert.Len(t, volMounts, 1)
	checkVolumeMount(t, volMounts[0], "config-volume",
		"/etc/rstudio-connect/rstudio-connect.gcfg", "rstudio-connect.gcfg", true)

	env := v.EnvVars()
	fmt.Printf("env: %+v\n", env)
	assert.Len(t, env, 0)
}

func TestCreateVolumeFactory_OffHost(t *testing.T) {
	con := &Connect{
		ObjectMeta: v1.ObjectMeta{
			Name:      "off-host",
			Namespace: "posit-team",
		},
		Spec: ConnectSpec{
			OffHostExecution: true,
		},
	}
	conf := &ConnectConfig{}

	v := con.CreateVolumeFactory(conf)

	vols := v.Volumes()
	fmt.Printf("Vols: %+v\n", vols)
	assert.Len(t, vols, 2)

	checkCMVolume(t, vols[0], "config-volume", "off-host-connect")
	checkCMVolume(t, vols[1], "template-config", "off-host-connect-templates")

	volMounts := v.VolumeMounts()
	fmt.Printf("VolMounts: %+v\n", volMounts)
	assert.Len(t, volMounts, 6)

	// config volumes (sorted by MountPath within the same volume name)
	checkVolumeMount(t, volMounts[0], "config-volume",
		"/etc/rstudio-connect/launcher/launcher.kubernetes.profiles.conf",
		"launcher.kubernetes.profiles.conf", true)
	checkVolumeMount(t, volMounts[1], "config-volume",
		"/etc/rstudio-connect/rstudio-connect.gcfg", "rstudio-connect.gcfg", true)
	checkVolumeMount(t, volMounts[2], "config-volume",
		"/etc/rstudio-connect/runtime.yaml", "runtime.yaml", true)

	// template volumes (sorted by MountPath within the same volume name)
	checkVolumeMount(t, volMounts[3], "template-config",
		"/var/lib/rstudio-connect-launcher/Kubernetes/job.tpl",
		"job.tpl", true)
	checkVolumeMount(t, volMounts[4], "template-config",
		"/var/lib/rstudio-connect-launcher/Kubernetes/rstudio-library-templates-data.tpl",
		"rstudio-library-templates-data.tpl", true)
	checkVolumeMount(t, volMounts[5], "template-config",
		"/var/lib/rstudio-connect-launcher/Kubernetes/service.tpl",
		"service.tpl", true)

	env := v.EnvVars()
	fmt.Printf("env: %+v\n", env)
	assert.Len(t, env, 0)
}

func TestCreateSecretVolumeFactory_AwsLicenseFile(t *testing.T) {
	con := &Connect{
		ObjectMeta: v1.ObjectMeta{
			Name:      "aws-license",
			Namespace: "posit-team",
		},
		Spec: ConnectSpec{
			Secret: SecretConfig{
				Type: product.SiteSecretAws,
			},
			License: product.LicenseSpec{
				Type: product.LicenseTypeFile,
			},
		},
	}
	v := con.CreateSecretVolumeFactory(&ConnectConfig{})

	vols := v.Volumes()
	fmt.Printf("Vols: %+v\n", vols)
	assert.Len(t, vols, 2)

	checkSecretVolume(t, vols[0], "key-volume", "aws-license-connect-secret-key", "secret.key", "secret.key")
	checkCsiVolume(t, vols[1], "license-volume", "secrets-store.csi.k8s.io", "secretProviderClass", "aws-license-connect-secrets", true)

	volMounts := v.VolumeMounts()
	fmt.Printf("VolMounts: %+v\n", volMounts)
	assert.Len(t, volMounts, 2)
	checkVolumeMount(t, volMounts[0], "key-volume", "/var/lib/rstudio-connect/db/secret.key", "secret.key", true)
	checkVolumeMount(t, volMounts[1], "license-volume", "/etc/rstudio-connect/license.lic", "pub.lic", true)

	env := v.EnvVars()
	fmt.Printf("env: %+v\n", env)
	assert.Len(t, env, 4)

	checkEnvVarFromSecret(t, env[0], "CONNECT_POSTGRES_PASSWORD", "aws-license-connect-db", "password")
	checkEnvVarFromSecret(t, env[1], "CONNECT_POSTGRES_INSTRUMENTATIONPASSWORD", "aws-license-connect-db", "password")
	checkEnvVarFromSecret(t, env[2], "DUMMY_SECRET_KEY", "aws-license-connect-secret-key", "secret.key")
	checkEnvVar(t, env[3], "RSC_LICENSE_FILE_PATH", "/etc/rstudio-connect/license.lic")
}

func TestCreateSecretVolumeFactory_AwsCsi(t *testing.T) {
	con := &Connect{
		ObjectMeta: v1.ObjectMeta{
			Name:      "aws-csi",
			Namespace: "posit-team",
		},
		Spec: ConnectSpec{
			Secret: SecretConfig{
				Type: product.SiteSecretAws,
			},
			License: product.LicenseSpec{
				Type: product.LicenseTypeKey,
				Key:  "test-key",
			},
		},
	}
	v := con.CreateSecretVolumeFactory(&ConnectConfig{})

	vols := v.Volumes()
	fmt.Printf("Vols: %+v\n", vols)
	assert.Len(t, vols, 2)

	checkSecretVolume(t, vols[0], "key-volume", "aws-csi-connect-secret-key", "secret.key", "secret.key")
	checkCsiVolume(t, vols[1], "secret-csi-volume", "secrets-store.csi.k8s.io", "secretProviderClass", "aws-csi-connect-secrets", true)

	volMounts := v.VolumeMounts()
	fmt.Printf("VolMounts: %+v\n", volMounts)
	assert.Len(t, volMounts, 2)
	checkVolumeMount(t, volMounts[0], "key-volume", "/var/lib/rstudio-connect/db/secret.key", "secret.key", true)
	checkVolumeMount(t, volMounts[1], "secret-csi-volume", "/mnt/dummy", "", true)

	env := v.EnvVars()
	fmt.Printf("env: %+v\n", env)
	assert.Len(t, env, 3)

	checkEnvVarFromSecret(t, env[0], "CONNECT_POSTGRES_PASSWORD", "aws-csi-connect-db", "password")
	checkEnvVarFromSecret(t, env[1], "CONNECT_POSTGRES_INSTRUMENTATIONPASSWORD", "aws-csi-connect-db", "password")
	checkEnvVarFromSecret(t, env[2], "DUMMY_SECRET_KEY", "aws-csi-connect-secret-key", "secret.key")
}

func TestCreateSecretVolumeFactory_Smtp(t *testing.T) {
	con := &Connect{
		ObjectMeta: v1.ObjectMeta{
			Name:      "aws-csi",
			Namespace: "posit-team",
		},
		Spec: ConnectSpec{
			Secret: SecretConfig{
				Type: product.SiteSecretAws,
			},
			License: product.LicenseSpec{
				Type: product.LicenseTypeKey,
				Key:  "test-key",
			},
		},
	}
	v := con.CreateSecretVolumeFactory(&ConnectConfig{
		Server: &ConnectServerConfig{
			EmailProvider: "SMTP",
		},
	})

	env := v.EnvVars()
	foundHost := false
	foundPort := false
	foundUser := false
	foundPassword := false
	for _, e := range env {
		if e.Name == "CONNECT_SMTP_HOST" {
			foundHost = true
		}
		if e.Name == "CONNECT_SMTP_PORT" {
			foundPort = true
		}
		if e.Name == "CONNECT_SMTP_USER" {
			foundUser = true
		}
		if e.Name == "CONNECT_SMTP_PASSWORD" {
			foundPassword = true
		}
	}
	assert.True(t, foundHost)
	assert.True(t, foundPort)
	assert.True(t, foundUser)
	assert.True(t, foundPassword)
}

func TestCreateSecretVolumeFactory_SmtpKubernetes(t *testing.T) {
	con := &Connect{
		ObjectMeta: v1.ObjectMeta{
			Name:      "k8s-secret",
			Namespace: "posit-team",
		},
		Spec: ConnectSpec{
			Secret: SecretConfig{
				Type:      product.SiteSecretKubernetes,
				VaultName: "site-secret",
			},
			License: product.LicenseSpec{
				Type: product.LicenseTypeKey,
				Key:  "test-key",
			},
		},
	}
	v := con.CreateSecretVolumeFactory(&ConnectConfig{
		Server: &ConnectServerConfig{
			EmailProvider: "SMTP",
		},
	})

	expected := map[string]string{
		"CONNECT_SMTP_HOST":     "pub-smtp-host",
		"CONNECT_SMTP_PORT":     "pub-smtp-port",
		"CONNECT_SMTP_USER":     "pub-smtp-user",
		"CONNECT_SMTP_PASSWORD": "pub-smtp-password",
	}
	found := map[string]bool{}
	for _, e := range v.EnvVars() {
		if key, ok := expected[e.Name]; ok {
			checkEnvVarFromSecret(t, e, e.Name, "site-secret", key)
			found[e.Name] = true
		}
	}
	assert.Len(t, found, len(expected))
}

func TestCreateSecretVolumeFactory_NoSmtpKubernetes(t *testing.T) {
	con := &Connect{
		ObjectMeta: v1.ObjectMeta{
			Name:      "k8s-secret",
			Namespace: "posit-team",
		},
		Spec: ConnectSpec{
			Secret: SecretConfig{
				Type:      product.SiteSecretKubernetes,
				VaultName: "site-secret",
			},
			License: product.LicenseSpec{
				Type: product.LicenseTypeKey,
				Key:  "test-key",
			},
		},
	}
	for name, cfg := range map[string]*ConnectConfig{
		"no email provider": {Server: &ConnectServerConfig{}},
		"no server section": {},
	} {
		v := con.CreateSecretVolumeFactory(cfg)
		for _, e := range v.EnvVars() {
			assert.NotContains(t, e.Name, "CONNECT_SMTP_", name)
		}
	}
}

func TestConnect_DefaultRuntimeYAML(t *testing.T) {
	r := require.New(t)

	con := &Connect{
		ObjectMeta: v1.ObjectMeta{
			Name:      "aws-csi",
			Namespace: "posit-team",
		},
		Spec: ConnectSpec{
			Secret: SecretConfig{
				Type: product.SiteSecretAws,
			},
			License: product.LicenseSpec{
				Type: product.LicenseTypeKey,
				Key:  "test-key",
			},
		},
	}

	runtimeYaml, err := con.DefaultRuntimeYAML()
	r.NoError(err)
	r.NotEqual(runtimeYaml, "")

	parsedRuntimeYaml := &product.ConnectRuntimeDefinition{}

	r.NoError(yaml.Unmarshal([]byte(runtimeYaml), parsedRuntimeYaml))

	r.Len(parsedRuntimeYaml.Images, 3)

	repo, _, ok := strings.Cut(parsedRuntimeYaml.Images[0].Name, ":")
	r.True(ok)
	r.Equal(repo, "ghcr.io/posit-dev/connect-content")
}

func TestConnect_DefaultRuntimeYAML_WithAdditionalImages(t *testing.T) {
	r := require.New(t)

	con := &Connect{
		ObjectMeta: v1.ObjectMeta{
			Name:      "additional-images",
			Namespace: "posit-team",
		},
		Spec: ConnectSpec{
			AdditionalRuntimeImages: []ConnectRuntimeImageSpec{
				{
					RVersion:      "4.6.0",
					PyVersion:     "3.14.0",
					OSVersion:     "ubuntu2204",
					QuartoVersion: "1.9.0",
					Repo:          "registry.example.com/custom/content",
				},
			},
		},
	}

	runtimeYaml, err := con.DefaultRuntimeYAML()
	r.NoError(err)
	r.NotEqual(runtimeYaml, "")

	parsedRuntimeYaml := &product.ConnectRuntimeDefinition{}
	r.NoError(yaml.Unmarshal([]byte(runtimeYaml), parsedRuntimeYaml))

	// 3 defaults + 1 additional
	r.Len(parsedRuntimeYaml.Images, 4)

	// Verify the additional image is last
	lastImage := parsedRuntimeYaml.Images[3]
	r.Contains(lastImage.Name, "r4.6.0-py3.14.0-ubuntu2204")
	r.Equal("4.6.0", lastImage.R.Installations[0].Version)
	r.Equal("3.14.0", lastImage.Python.Installations[0].Version)
}

func TestConnect_DefaultRuntimeYAML_AdditionalImagesDefaultRepo(t *testing.T) {
	r := require.New(t)

	con := &Connect{
		ObjectMeta: v1.ObjectMeta{
			Name:      "default-repo",
			Namespace: "posit-team",
		},
		Spec: ConnectSpec{
			AdditionalRuntimeImages: []ConnectRuntimeImageSpec{
				{
					RVersion:      "4.6.0",
					PyVersion:     "3.14.0",
					OSVersion:     "ubuntu2204",
					QuartoVersion: "1.9.0",
					// No repo specified - should default
				},
			},
		},
	}

	runtimeYaml, err := con.DefaultRuntimeYAML()
	r.NoError(err)

	parsedRuntimeYaml := &product.ConnectRuntimeDefinition{}
	r.NoError(yaml.Unmarshal([]byte(runtimeYaml), parsedRuntimeYaml))

	r.Len(parsedRuntimeYaml.Images, 4)

	// Verify it uses default repo
	lastImage := parsedRuntimeYaml.Images[3]
	r.Contains(lastImage.Name, "ghcr.io/posit-dev/connect-content:")
}

func TestConnect_DefaultRuntimeYAML_AdditionalImageInvalid(t *testing.T) {
	r := require.New(t)

	con := &Connect{
		ObjectMeta: v1.ObjectMeta{
			Name:      "invalid-image",
			Namespace: "posit-team",
		},
		Spec: ConnectSpec{
			AdditionalRuntimeImages: []ConnectRuntimeImageSpec{
				{
					RVersion: "4.6.0",
					// Missing PyVersion - should cause GenerateImageEntry to fail
					OSVersion:     "ubuntu2204",
					QuartoVersion: "1.9.0",
				},
			},
		},
	}

	_, err := con.DefaultRuntimeYAML()
	r.Error(err)
}

func TestConnect_CreateSessionVolumeFactory(t *testing.T) {
	con := &Connect{
		ObjectMeta: v1.ObjectMeta{
			Name:      "aws-csi",
			Namespace: "posit-team",
		},
		Spec: ConnectSpec{
			Secret: SecretConfig{
				Type: product.SiteSecretAws,
			},
			License: product.LicenseSpec{
				Type: product.LicenseTypeKey,
				Key:  "test-key",
			},
		},
	}

	v := con.CreateSessionVolumeFactory(context.TODO())

	// should just be an init volume by default...
	vols := v.Volumes()
	assert.Len(t, vols, 1)

	checkEmptyVolume(t, vols[0], "init-volume")

	volMounts := v.VolumeMounts()
	assert.Len(t, volMounts, 1)
	checkVolumeMount(t, volMounts[0], "init-volume", "/opt/rstudio-connect/", "", false)

	env := v.EnvVars()
	assert.Len(t, env, 0)

	// the init-runtime container should not force a registry pull on every start
	initContainers := v.InitContainers()
	assert.Len(t, initContainers, 1)
	assert.Equal(t, "init-runtime", initContainers[0].Name)
	assert.Equal(t, corev1.PullIfNotPresent, initContainers[0].ImagePullPolicy)

	// and if you don't have a special secret env var
	con.Spec.SessionConfig = &product.SessionConfig{
		Pod: &product.PodConfig{
			Env: []corev1.EnvVar{
				{
					Name:  "TEST_ENV",
					Value: "secret://some-session/some-key",
				},
				{
					Name:  "ANOTHER_ENV",
					Value: "secret://site-chicken/another-key",
				},
			},
		},
	}

	v = con.CreateSessionVolumeFactory(context.TODO())

	vols = v.Volumes()
	assert.Len(t, vols, 1)

	checkEmptyVolume(t, vols[0], "init-volume")

	volMounts = v.VolumeMounts()
	assert.Len(t, volMounts, 1)
	checkVolumeMount(t, volMounts[0], "init-volume", "/opt/rstudio-connect/", "", false)

	env = v.EnvVars()
	assert.Len(t, env, 2)

	// but if you add some secret shenanigans... things get wild

	con.Spec.SessionConfig = &product.SessionConfig{
		Pod: &product.PodConfig{
			Env: []corev1.EnvVar{
				{
					Name:  "TEST_ENV",
					Value: "secret://site-session/the-key",
				},
			},
		},
	}

	v = con.CreateSessionVolumeFactory(context.TODO())

	vols = v.Volumes()
	assert.Len(t, vols, 2)

	checkEmptyVolume(t, vols[0], "init-volume")
	// csi volume is present...
	checkCsiVolume(t, vols[1], "session-csi", "secrets-store.csi.k8s.io", "secretProviderClass", "aws-csi-connect-site-session", true)

	volMounts = v.VolumeMounts()
	assert.Len(t, volMounts, 2)
	checkVolumeMount(t, volMounts[0], "init-volume", "/opt/rstudio-connect/", "", false)
	// dummy mount is present
	checkVolumeMount(t, volMounts[1], "session-csi", "/mnt/all-secrets", "", true)

	env = v.EnvVars()
	assert.Len(t, env, 1)
	checkEnvVarFromSecret(t, env[0], "TEST_ENV", "aws-csi-connect-site-session", "the-key")

	// and if you use secret shenanigans AND DSN... you don't need the dummy mount
	con.Spec.DsnSecret = "some-dsn-secret-key"

	v = con.CreateSessionVolumeFactory(context.TODO())

	vols = v.Volumes()
	assert.Len(t, vols, 2)

	checkCsiVolume(t, vols[0], "dsn-volume", "secrets-store.csi.k8s.io", "secretProviderClass", "aws-csi-connect-site-session", true)
	checkEmptyVolume(t, vols[1], "init-volume")

	volMounts = v.VolumeMounts()
	assert.Len(t, volMounts, 2)
	// no dummy mount!
	checkVolumeMount(t, volMounts[0], "dsn-volume", "/etc/odbc.ini", "odbc.ini", true)
	checkVolumeMount(t, volMounts[1], "init-volume", "/opt/rstudio-connect/", "", false)

	env = v.EnvVars()
	assert.Len(t, env, 1)
	checkEnvVarFromSecret(t, env[0], "TEST_ENV", "aws-csi-connect-site-session", "the-key")
}

func TestConnect_SiteSessionSecretProviderClass(t *testing.T) {
	con := &Connect{
		ObjectMeta: v1.ObjectMeta{
			Name:      "aws-csi",
			Namespace: "posit-team",
		},
		Spec: ConnectSpec{
			Secret: SecretConfig{
				Type: product.SiteSecretAws,
			},
			License: product.LicenseSpec{
				Type: product.LicenseTypeKey,
				Key:  "test-key",
			},
		},
	}

	// should be nil when no secret env vars defined
	spc, err := con.SiteSessionSecretProviderClass(context.TODO())
	assert.Nil(t, err)
	assert.Nil(t, spc)

	// and nil when no valid secrets in env vars

	con.Spec.SessionConfig = &product.SessionConfig{
		Pod: &product.PodConfig{
			Env: []corev1.EnvVar{
				{
					Name:  "TEST_ENV",
					Value: "secret://some-session/some-key",
				},
				{
					Name:  "ANOTHER_ENV",
					Value: "secret://site-chicken/some-key",
				},
			},
		},
	}
	spc, err = con.SiteSessionSecretProviderClass(context.TODO())
	assert.Nil(t, err)
	assert.Nil(t, spc)

	// should have a SPC defined when there is a secret env var defined
	con.Spec.SessionConfig = &product.SessionConfig{
		Pod: &product.PodConfig{
			Env: []corev1.EnvVar{
				{
					Name:  "TEST_ENV",
					Value: "secret://site-session/some-key",
				},
			},
		},
	}

	spc, err = con.SiteSessionSecretProviderClass(context.TODO())
	assert.Nil(t, err)
	assert.NotNil(t, spc)
	assert.Equal(t, v12.Provider("aws"), spc.Spec.Provider)
	assert.Contains(t, spc.Spec.Parameters["objects"], "some-key")
	assert.NotContains(t, spc.Spec.Parameters["objects"], "/some-key")

	// TODO: note that a secret like "secret://site-session//a-key" would look for "/a-key" in the secret
	//   this is currently untested behavior, but should be courtesy of TrimPrefix
}

func TestDefaultContentInitImage(t *testing.T) {
	r := require.New(t)
	r.Equal("ghcr.io/posit-dev/connect-content-init:2026.12.0", DefaultContentInitImage("docker.io/posit/connect:2026.12.0-ubuntu-24.04"))
	r.Equal("ghcr.io/posit-dev/connect-content-init:2026.12.0", DefaultContentInitImage("docker.io/posit/connect:2026.12.0-ubuntu-24.04-std"))
	r.Equal("ghcr.io/posit-dev/connect-content-init:2026.12.0", DefaultContentInitImage("docker.io/posit/connect:2026.12.0"))
	r.Equal("ghcr.io/posit-dev/connect-content-init:2024.06.0", DefaultContentInitImage("ghcr.io/rstudio/rstudio-connect:ubuntu2204-2024.06.0"))
	r.Equal("ghcr.io/posit-dev/connect-content-init:2026.12.0", DefaultContentInitImage("docker.io/posit/connect:2026.12.0-ubuntu-24.04@sha256:abc"))
	// no usable version in the tag
	r.Equal("ghcr.io/posit-dev/connect-content-init:"+fallbackContentInitTag, DefaultContentInitImage("docker.io/posit/connect:ubuntu-24.04"))
	r.Equal("ghcr.io/posit-dev/connect-content-init:"+fallbackContentInitTag, DefaultContentInitImage(""))
}

func TestUnrecognisedRuntimeImages(t *testing.T) {
	c := &Connect{Spec: ConnectSpec{AdditionalRuntimeImages: []ConnectRuntimeImageSpec{
		{RVersion: "4.4.1", PyVersion: "3.12.4", OSVersion: "ubuntu2204", QuartoVersion: "1.4.557"},
		{RVersion: "4.4.9", PyVersion: "3.12.99", OSVersion: "ubuntu2204", QuartoVersion: "1.4.557"},
		{RVersion: "4.4.9", PyVersion: "3.12.99", OSVersion: "ubuntu2204", QuartoVersion: "1.4.557", Repo: "example.com/x"},
	}}}
	require.Equal(t, []string{"R4.4.9 Python3.12.99 ubuntu2204"}, c.UnrecognisedRuntimeImages())
}

func TestConnectRuntimeImageSpec_LegacyRepoIsMapped(t *testing.T) {
	r := require.New(t)

	// Objects created before the default changed store the old default repository, so it maps like an omitted repo.
	for _, repo := range []string{"", "ghcr.io/rstudio/content-pro", "ghcr.io/posit-dev/connect-content", "docker.io/posit/connect-content"} {
		spec := ConnectRuntimeImageSpec{RVersion: "4.4.1", PyVersion: "3.12.4", OSVersion: "ubuntu2204", QuartoVersion: "1.4.557", Repo: repo}
		def, ok := spec.ResolveProductDefinition()
		r.True(ok, repo)
		want := "ghcr.io/posit-dev/connect-content:R4.4.3-python3.12.15-ubuntu-22.04"
		if repo == "docker.io/posit/connect-content" {
			want = "docker.io/posit/connect-content:R4.4.3-python3.12.15-ubuntu-22.04"
		}
		r.Equal(want, def.MustGenerateImageEntry().Name, repo)
	}

	// R before 4.2 has no posit image and stays on the old repository.
	spec := ConnectRuntimeImageSpec{RVersion: "4.1.3", PyVersion: "3.10.11", OSVersion: "ubuntu2204", QuartoVersion: "1.3.340", Repo: "ghcr.io/rstudio/content-pro"}
	def, ok := spec.ResolveProductDefinition()
	r.True(ok)
	r.Equal("ghcr.io/rstudio/content-pro:r4.1.3-py3.10.11-ubuntu2204", def.MustGenerateImageEntry().Name)

	// Any other repository is used as given.
	spec = ConnectRuntimeImageSpec{RVersion: "4.4.1", PyVersion: "3.12.4", OSVersion: "ubuntu2204", QuartoVersion: "1.4.557", Repo: "registry.example.com/custom/content"}
	def, ok = spec.ResolveProductDefinition()
	r.True(ok)
	r.Equal("registry.example.com/custom/content:r4.4.1-py3.12.4-ubuntu2204", def.MustGenerateImageEntry().Name)
}
