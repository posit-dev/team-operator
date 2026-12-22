# Workbench Configuration Guide

This guide covers configuration of Posit Workbench in Team Operator, including options for authentication, off-host execution, IDE settings, data integrations, and advanced features.

## Overview

Posit Workbench provides an interactive development environment for data science teams. In Team Operator, Workbench runs on Kubernetes with off-host execution enabled by default. User sessions run as separate Kubernetes Jobs rather than on the Workbench server pod itself.

When configured via a Site resource, Workbench does the following:
- Uses the Kubernetes Job Launcher for session management
- Supports multiple IDEs (RStudio, VS Code, Positron, Jupyter)
- Integrates with Site-level authentication
- Provides load balancing across multiple replicas
- Connects to data platforms like Databricks and Snowflake

## Table of Contents

1. [Basic Configuration](#basic-configuration)
2. [Authentication](#authentication)
3. [Off-Host Execution / Kubernetes Launcher](#off-host-execution--kubernetes-launcher)
4. [IDE Configuration](#ide-configuration)
5. [Data Integrations](#data-integrations)
6. [Session Customization](#session-customization)
   - [Session Group Labels (OpenCost / Infracost)](#session-group-labels-opencost--infracost)
7. [Non-Root Execution Mode](#non-root-execution-mode)
8. [Experimental Features](#experimental-features)
9. [Example Configurations](#example-configurations)
10. [Troubleshooting](#troubleshooting)

---

## Basic Configuration

### Enabling/Disabling Workbench

Workbench can be suspended or permanently torn down using the `enabled` and `teardown` fields.

#### Suspending Workbench (non-destructive)

Setting `enabled: false` suspends Workbench: the Deployment, Service, and Ingress are removed, but the PVC, database, and secrets are preserved. Re-enabling restores full service with all existing data intact.

```yaml
spec:
  workbench:
    enabled: false   # suspend — data is preserved
```

**When to use `enabled: false`:**

- Customer does not have a Workbench license yet — deploy the site without Workbench and enable it once a license is purchased
- Temporarily pause Workbench during a maintenance window or cost-saving period
- Stop Workbench while retaining all user home directories and configuration for a possible return

**Re-enabling Workbench** after a suspend is as simple as removing the field or setting it back to `true`:

```yaml
spec:
  workbench:
    enabled: true   # or omit the field entirely — defaults to true
```

#### Tearing down Workbench (destructive)

To permanently destroy all Workbench resources — including the database, secrets, and PVC — set both `enabled: false` and `teardown: true`:

```yaml
spec:
  workbench:
    enabled: false
    teardown: true   # DESTRUCTIVE: deletes database, secrets, and PVC
```

**This is irreversible.** Re-enabling Workbench after a teardown starts completely fresh with a new empty database and no prior user home directories or configuration.

**When to use `teardown: true`:**

- Permanently decommissioning Workbench with no intent to restore data
- Reclaiming cluster storage after migrating to a different Workbench instance
- Explicitly wiping Workbench to start fresh

> **Note:** `teardown: true` has no effect while `enabled` is `true` or unset. You must set `enabled: false` first.

---

### Image and Resources

Configure the Workbench server image and basic settings:

```yaml
apiVersion: core.posit.team/v1beta1
kind: Site
metadata:
  name: my-site
  namespace: posit-team
spec:
  workbench:
    # Server image (required)
    image: "ghcr.io/posit-dev/workbench:jammy-2024.12.0"

    # Image pull policy
    imagePullPolicy: IfNotPresent

    # Number of replicas (enables load balancing when > 1)
    replicas: 2

    # URL prefix for ingress (default: "workbench")
    domainPrefix: workbench
```

### Licensing

Workbench requires a valid license. Configure via Kubernetes Secret:

```yaml
spec:
  workbench:
    license:
      type: FILE
      existingSecretName: license
      existingSecretKey: pw.lic
```

License types:
- `FILE`: License file stored in a Kubernetes Secret
- `KEY`: License key as an environment variable

### Volume Configuration

Workbench uses persistent storage for user home directories:

```yaml
spec:
  workbench:
    # Primary volume for /home directories
    volume:
      create: true
      size: "100Gi"
      accessModes:
        - "ReadWriteMany"
      storageClassName: "efs-sc"  # Optional: use specific storage class

    # Additional volumes (mounted to all sessions)
    additionalVolumes:
      - pvcName: project-data
        mountPath: /mnt/projects
        readOnly: false
      - pvcName: shared-datasets
        mountPath: /mnt/datasets
        readOnly: true
```

When `replicas > 1`, a shared storage volume is automatically created at `/mnt/shared-storage` for load balancing state.

### Node Placement

Control where Workbench server pods are scheduled:

```yaml
spec:
  workbench:
    # Node selector for server pods
    nodeSelector:
      node-type: posit-products

    # Tolerations for server pods
    tolerations:
      - key: "dedicated"
        operator: "Equal"
        value: "posit"
        effect: "NoSchedule"
```

### Environment Variables

Add custom environment variables to the Workbench server:

```yaml
spec:
  workbench:
    addEnv:
      R_LIBS_SITE: "/opt/R/libraries"
      MY_CUSTOM_VAR: "value"
```

---

## Authentication

Workbench integrates with Site-level authentication. Supported methods:

### OIDC Authentication

```yaml
spec:
  workbench:
    auth:
      type: "oidc"
      clientId: "workbench-client-id"
      issuer: "https://idp.example.com"

      # Claim mappings
      usernameClaim: "preferred_username"  # Optional

      # Request scopes (optional)
      scopes:
        - "openid"
        - "profile"
        - "email"
```

### SAML Authentication

```yaml
spec:
  workbench:
    auth:
      type: "saml"
      samlMetadataUrl: "https://idp.example.com/metadata"

      # Attribute mappings (optional if using a profile)
      samlIdPAttributeProfile: "azure"  # Use preset profile
      # Or specify custom attributes:
      samlUsernameAttribute: "http://schemas.xmlsoap.org/ws/2005/05/identity/claims/name"
      samlEmailAttribute: "http://schemas.xmlsoap.org/ws/2005/05/identity/claims/emailaddress"
```

### Password Authentication

For development environments only:

```yaml
spec:
  workbench:
    auth:
      type: "password"
```

### User Provisioning

Control automatic user account creation:

```yaml
spec:
  workbench:
    # Automatically create user accounts on first login
    createUsersAutomatically: true

    # Groups with admin dashboard access
    adminGroups:
      - workbench-admin
      - platform-admins

    # Groups with superuser (full) admin access
    adminSuperuserGroups:
      - workbench-superadmin
```

### Custom Login Page

Customize the login page with HTML content:

```yaml
spec:
  workbench:
    authLoginPageHtml: |
      <div style="text-align: center; padding: 20px;">
        <h2>Welcome to Data Science Platform</h2>
        <p>Please log in with your corporate credentials.</p>
      </div>
```

The HTML content is mounted at `/etc/rstudio/login.html` and must be less than 64KB.

---

## Off-Host Execution / Kubernetes Launcher

Off-host execution runs user sessions as Kubernetes Jobs, providing isolation, resource management, and scalability. This is enabled by default in Team Operator.

### How It Works

1. User requests a session (RStudio, VS Code, Jupyter, etc.)
2. Workbench's Kubernetes Launcher creates a Kubernetes Job
3. The session runs in its own pod with configured resources
4. Session connects back to Workbench for proxying and management

### Session Images

Configure the container images available for sessions:

```yaml
spec:
  workbench:
    # Default session image
    defaultSessionImage: "ghcr.io/posit-dev/workbench-session:jammy-2024.12.0"

    # Additional session images users can select
    extraSessionImages:
      - "ghcr.io/posit-dev/workbench-session:gpu-2024.12.0"
      - "ghcr.io/posit-dev/workbench-session:ml-2024.12.0"
      - "custom-registry.io/custom-session:latest"
```

#### Image Display Labels

By default, the New Session image picker shows the image URL. To show a friendly name instead, add a `::Label` suffix to the entry. Labeled and unlabeled entries can be mixed:

```yaml
spec:
  workbench:
    defaultSessionImage: "ghcr.io/posit-dev/workbench-session:jammy-2024.12.0::Ubuntu Jammy (default)"
    extraSessionImages:
      - "ghcr.io/posit-dev/workbench-session:gpu-2024.12.0::GPU Session"
      - "custom-registry.io/custom-session:latest"
```

The operator also writes the session image, without its label, to `launcher-sessions-container-image` in `rserver.conf`. Workbench features that start their own jobs, such as AgentsView, use this setting.

The full `image::Label` string is passed to `container-images` in `launcher.kubernetes.profiles.conf`. The operator strips the label wherever it needs a bare image reference: `default-container-image` and the image pre-pull DaemonSet. See the [Kubernetes plugin documentation](https://docs.posit.co/ide/server-pro/admin/job_launcher/kubernetes_plugin.html) for details.

### Session Init Containers

Configure init containers that run before session containers:

```yaml
spec:
  workbench:
    # Init container image for sessions
    sessionInitContainerImageName: "busybox"
    sessionInitContainerImageTag: "latest"
```

### Resource Profiles

Resource profiles define CPU and memory allocations that users can select:

```yaml
spec:
  workbench:
    experimentalFeatures:
      resourceProfiles:
        default:
          name: "Small"
          cpus: "1"
          mem-mb: "2000"
        medium:
          name: "Medium"
          cpus: "2"
          mem-mb: "4000"
        large:
          name: "Large"
          cpus: "4"
          mem-mb: "8000"
        gpu:
          name: "GPU Enabled"
          cpus: "4"
          mem-mb: "16000"
          nvidia-gpus: "1"
          placement-constraints: "node-type:gpu"
```

**Resource Profile Fields:**

| Field | Description |
|-------|-------------|
| `name` | Display name in UI |
| `cpus` | CPU limit |
| `cpus-request` | CPU request (defaults to ratio of limit) |
| `mem-mb` | Memory limit in MB |
| `mem-mb-request` | Memory request (defaults to ratio of limit) |
| `nvidia-gpus` | NVIDIA GPU count |
| `amd-gpus` | AMD GPU count |
| `placement-constraints` | Node selector as `key:value` pairs |

### Restricting resource profiles by group or user

By default every user can pick every resource profile. `resourceProfileAccess` restricts which profiles are offered
to which users and groups. Each entry becomes a section of the launcher's `launcher.kubernetes.profiles.conf`:

```yaml
spec:
  workbench:
    experimentalFeatures:
      resourceProfiles:
        default:
          name: "Small"
          cpus: "1"
          mem-mb: "2000"
          placement-constraints: "node-type:default"
        large:
          name: "Large"
          cpus: "4"
          mem-mb: "16000"
          placement-constraints: "node-type:large"
        xl:
          name: "Extra Large"
          cpus: "16"
          mem-mb: "64000"
          placement-constraints: "node-type:highmem"
      resourceProfileAccess:
        - match: "*"            # everyone
          resourceProfiles: [default]
        - match: "@power-users" # members of the power-users group
          resourceProfiles: [default, large, xl]
        - match: "@it-admins"
          resourceProfiles: [default, large, xl]
        - match: "jdoe"         # a single user
          resourceProfiles: [default, large]
```

This renders:

```ini
[*]
container-images=...
default-container-image=...
allow-unknown-images=1
placement-constraints=node-type:default
cpu-request-ratio=0.6
memory-request-ratio=0.8
resource-profiles=default
allow-custom-resources=0

[@power-users]
allow-unknown-images=1
placement-constraints=node-type:default,node-type:large,node-type:highmem
resource-profiles=default,large,xl
allow-custom-resources=0

[@it-admins]
...

[jdoe]
...
```

**How `match` works:**

| `match` | Applies to |
|---------|------------|
| `"*"` | Every user |
| `"@<group>"` | Members of the group |
| `"<username>"` | That user |

**Precedence.** The launcher resolves `launcher.kubernetes.profiles.conf` one key at a time. A user section beats a
group section, and a group section beats `[*]`. When a user is in several listed groups, the section written **later**
in the file wins: file order decides, not the group name or GID. The operator writes `[*]` first, then group entries
in list order, then user entries in list order, so put the most permissive group last.
A key that a section doesn't set falls back to the less specific section. For example, container images and request
ratios are only set in `[*]` and apply to everyone.

> **Warning: overlapping groups don't combine.** Sections replace each other's `resource-profiles`; they never merge
> them. With this list, a user in both `power-users` and `gpu` gets **only** `gpu`, because `[@gpu]` is written later:
>
> ```yaml
> resourceProfileAccess:
>   - match: "@power-users"
>     resourceProfiles: [default, large, xl]
>   - match: "@gpu"
>     resourceProfiles: [gpu]
> ```
>
> To give those users both sets, list the full set on the later group (`resourceProfiles: [default, large, xl, gpu]`)
> or create a combined group (for example `@power-gpu-users`) and list it last.

**The `"*"` entry.** If the list has a `"*"` entry, its `resourceProfiles` (in the order given) replace the profiles
offered to everyone. Without a `"*"` entry, everyone keeps every profile, as before. That's still useful for
restricting a single group or user to fewer profiles. Listing a group without a `"*"` entry does not take profiles away
from anyone else.

**Generated sections.** Each non-`"*"` section only sets `resource-profiles`, the placement constraints of its own
profiles, and copies `allow-unknown-images` and `allow-custom-resources` from `[*]`. The operator always writes both
of those keys, so leaving them out would override `[*]` with `0` for those users. If none of a section's profiles has
placement constraints but another section has some, the section writes an empty `placement-constraints=`. Otherwise it
could inherit them from `[*]`, from a group section the user is in, or from an earlier group section, and Workbench
offers inherited constraints as a node selector in the New Session dialog.

**Validation.** Every entry in `resourceProfiles` must be a key of `resourceProfiles`, or of the default profiles
(`default`, `medium`, `zz-large`) if you haven't defined any, and may appear only once per entry. `match` values must be
unique, and must be `*`, `@<group>` or `<username>`. A username or group name can't start with `*`, and `match` can't
contain whitespace or square brackets. Whitespace is rejected conservatively, because Workbench user provisioning
normalizes group names (see the notes below), so provisioned group names never contain it. The Site's schema enforces
all of this, so `kubectl apply` rejects an invalid list. The operator checks the list again as defense in depth. If
that check ever fails, the Site's `Ready` and `Progressing` conditions show the error, and the last applied Workbench
configuration is kept.

**Notes:**

- Group sections match the user's NSS/POSIX groups as seen inside the Workbench pod, for example groups provisioned
  through SCIM. A group name that doesn't resolve there never matches.
- With Workbench [user provisioning](https://docs.posit.co/ide/server-pro/admin/user_provisioning/user_provisioning.html)
  (SCIM or just-in-time), group names are normalized for Linux: lowercased, spaces replaced with underscores, invalid
  characters removed, and truncated to 32 characters. `match` must use the normalized name. For example, an identity
  provider group "Data Science" is matched with `@data_science`. This fits with `match` rejecting whitespace.
- A group section can reference a group that doesn't exist yet. The launcher logs
  `Cannot query group information for group <name>` at startup, and the section takes effect once the group exists,
  without a restart.
- Group membership changes are picked up without a restart, but can take several minutes to show in the New Session
  dialog. Signing out and back in doesn't speed this up.
- When a user is allowed only one profile, Workbench has been observed to hide the resource profile selector and use
  that profile.
- Two behaviors documented by Posit haven't been exercised in our testing: a username entry overriding group entries,
  and the launcher rejecting a request for a disallowed profile (rather than only hiding it in the dialog).
- The launcher has no setting for a default resource profile, so `resourceProfileAccess` doesn't offer one either.
  Profiles are written to `resource-profiles` in the order you list them.
- Upgrade the operator before applying a Site that uses `resourceProfileAccess`. An older operator's CRD doesn't know
  the field and the API server silently drops it, so no restriction is applied.

### Extra Profile Sections

You can add your own sections to `launcher.kubernetes.profiles.conf` with `additionalConfigs`. The operator writes the sections it generates first, then your content after them.

On a `Site` resource:

```yaml
spec:
  workbench:
    additionalConfigs:
      launcher.kubernetes.profiles.conf: |
        [@power-users]
        max-cpus=16
```

On a `Workbench` resource, the same field is under `workbench-ini-config`:

```yaml
spec:
  config:
    workbench-ini-config:
      additionalConfigs:
        launcher.kubernetes.profiles.conf: |
          [@power-users]
          max-cpus=16
```

### User and Group Lookup (NSS)

By default, the operator does not write `/etc/rstudio/workbench-nss.conf`. Workbench creates this file itself and uses the local unix socket. To override this, set `workbench_nss.conf` (with an underscore) in the session config. This setting exists only on a `Workbench` resource, not on a `Site`. The operator then mounts `/etc/rstudio/workbench-nss.conf` (with a hyphen, the name Workbench reads) with the address you give:

```yaml
spec:
  config:
    workbench-session-ini-config:
      workbench_nss.conf:
        server-address: unix:/var/run/rstudio-server/rstudio-rserver/user-service.socket
```

### Request Ratios

Control the ratio of requests to limits for session pods:

```yaml
spec:
  workbench:
    experimentalFeatures:
      # CPU requests = limits * 0.6 (default)
      cpuRequestRatio: "0.6"

      # Memory requests = limits * 0.8 (default)
      memoryRequestRatio: "0.8"
```

### Session Configuration Details

Sessions are configured via launcher templates. The operator manages these files:

- `job.tpl` - Kubernetes Job template
- `service.tpl` - Service template for session connectivity
- `rstudio-library-templates-data.tpl` - Configuration data injected into templates

---

## IDE Configuration

### Default R Version

Set `rsessionWhich` to choose the R executable Workbench uses by default. The operator writes it to `rsession-which-r` in `rserver.conf`. If you leave it empty, Workbench picks its own default.

```yaml
spec:
  workbench:
    rsessionWhich: "/opt/R/4.4.1/bin/R"
```

See the [Workbench documentation](https://docs.posit.co/ide/server-pro/admin/r/configuring_default.html) for details.

### Package Manager URL

When Package Manager is enabled, the operator sets `posit-package-manager-url` in `rserver.conf` to the Package Manager server address, for example `https://packagemanager.example.com`. Workbench then uses the first R repository that Package Manager lists, with binaries for the Linux distribution of the session.

Workbench does not support `posit-package-manager-url` together with repositories in `repos.conf`, so the operator writes only one of them. Your own settings win, and settings in `additionalConfigs` or `additionalSessionConfigs` win over `spec.packageManagerUrl`:

| You set | The operator writes |
|---------|---------------------|
| Nothing | `posit-package-manager-url` |
| `spec.packageManagerUrl` | That URL as `CRAN` in `repos.conf` |
| `repos.conf` in `additionalSessionConfigs`, with a `CRAN` entry | Nothing |
| `repos.conf` in `additionalSessionConfigs`, without a `CRAN` entry | The Site's Package Manager as `CRAN` in `repos.conf`, before your entries |
| `posit-package-manager-url` in `additionalConfigs` for `rserver.conf` | Nothing |
| `r-cran-repos` or `r-cran-repos-file` in `additionalSessionConfigs` for `rsession.conf` | Nothing |

Positron Pro reads its default repositories from `repos.conf` and does not use `posit-package-manager-url`. To set a default repository for Positron Pro, set `spec.packageManagerUrl` to a full repository URL, for example `https://packagemanager.example.com/cran/__linux__/jammy/latest`. RStudio Pro then uses that URL too.

### Session Timeout for All IDEs

Set `sessionTimeoutKillHours` on the Workbench spec to use one session timeout for every IDE that supports it (RStudio Pro, VS Code and Positron Pro). It applies only where the IDE's own value is unset. A per-IDE value always wins. A value of 0 turns the timeout off, both here and per IDE.

```yaml
spec:
  workbench:
    sessionTimeoutKillHours: 8
    positronConfig:
      sessionTimeoutKillHours: 24  # Positron keeps 24; VS Code uses 8
```

For RStudio, the per-IDE value is `session-timeout-kill-hours` in `additionalSessionConfigs` for `rsession.conf`. If you set it there, the operator does not write its own.

If no value is set, RStudio uses the Workbench default and Positron has no timeout. VS Code has no timeout when you omit `vsCodeConfig`, and uses 1 hour when `vsCodeConfig` sets other fields but no timeout. Jupyter has no matching setting (it uses `session-cull-minutes` and `session-shutdown-minutes`, which you can set under `jupyterConfig`), so it is not affected.

### RStudio IDE

RStudio is enabled by default. Configure via the Workbench spec:

```yaml
spec:
  workbench:
    experimentalFeatures:
      # First project template path
      firstProjectTemplatePath: "/opt/templates/default-project"

      # Session save behavior: "no", "ask", or "yes"
      sessionSaveActionDefault: "no"  # Recommended for Kubernetes
```

### VS Code / Code Server

```yaml
spec:
  workbench:
    # VS Code extensions to pre-install
    vsCodeExtensions:
      - "ms-python.python"
      - "quarto.quarto"
      - "posit.shiny"
      - "REditorSupport.r"

    # VS Code user settings (JSON)
    vsCodeUserSettings:
      editor.fontSize:
        raw: "14"
      editor.tabSize:
        raw: "2"

    # VS Code-specific settings
    vsCodeConfig:
      enabled: 1  # 1 = enabled (default)
      sessionTimeoutKillHours: 1

    experimentalFeatures:
      # Custom VS Code executable path
      vsCodePath: "/opt/code-server/bin/code-server"

      # Extensions directory for shared extensions
      vsCodeExtensionsDir: "/mnt/extensions/vscode"
```

### Positron IDE

Positron is Posit's next-generation IDE. Enable and configure it:

```yaml
spec:
  workbench:
    positronConfig:
      enabled: 1
      exe: "/opt/positron/bin/positron"
      args: "--host=0.0.0.0"

      # Default session image for Positron
      defaultSessionContainerImage: "ghcr.io/posit-dev/positron-session:latest"

      # Additional Positron session images
      sessionContainerImages:
        - "ghcr.io/posit-dev/positron-session:gpu"

      # Session behavior
      sessionNoProfile: 1  # Skip .profile loading
      userDataDir: "/home/{user}/.positron"
      allowFileDownloads: 1
      allowFileUploads: 1
      sessionTimeoutKillHours: 24

      # Positron extensions
      extensions:
        - "posit.positron-r"
        - "posit.positron-python"

      # User settings (JSON)
      userSettings:
        editor.fontSize:
          raw: "14"
```

#### Pinning a Positron Pro version

Set `positronConfig.version` to pin a specific Positron Pro release for
sessions and the Workbench server pod. When set, team-operator:

- Writes the three `launcher-positron-init-container-*` keys to
  `rserver.conf` so Workbench's Launcher attaches the
  `posit/workbench-positron-init:<version>` init container to every
  session pod (delivering the pinned binary onto a shared volume).
- Adds the same `positron-init` init container to the Workbench server
  pod and mounts its output at
  `/usr/lib/rstudio-server/bin/positron-server/<version>`, so the
  server serves browser assets from the same build the sessions run.
  Without this, the server serves its bundled Positron's assets and
  sessions fail with "The editor failed to load".
- Auto-derives `positronConfig.exe` to
  `/usr/lib/rstudio-server/bin/positron-server/<version>/bin/positron-server`
  (the path the init container delivers to). Setting `exe` explicitly
  always wins — your override is preserved.
- Leaves Workbench using its bundled Positron when `version` is empty.

Workbench ignores a configured `exe` older than its bundled Positron, so
pin a version at least as new as the one bundled in your Workbench image.

```yaml
spec:
  workbench:
    positronConfig:
      version: "2026.04.0-269"
```

### Jupyter Notebooks and JupyterLab

```yaml
spec:
  workbench:
    jupyterConfig:
      # Enable Jupyter Notebook Classic
      notebooksEnabled: 1

      # Enable JupyterLab (default: enabled)
      labsEnabled: 1

      # Custom Jupyter executable
      jupyterExe: "/opt/python/bin/jupyter"

      # Version detection (default: "auto")
      labVersion: "auto"
      notebookVersion: "auto"

      # Idle kernel culling (minutes)
      sessionCullMinutes: 120

      # Shutdown after idle (minutes)
      sessionShutdownMinutes: 5

      # Default session image for Jupyter
      defaultSessionContainerImage: "ghcr.io/posit-dev/jupyter-session:latest"
```

---

## Data Integrations

### Databricks Integration

Connect to one or more Databricks workspaces:

```yaml
spec:
  workbench:
    databricks:
      production:
        name: "Production Workspace"
        url: "https://production.cloud.databricks.com"
        clientId: "databricks-app-client-id"
        tenantId: "azure-tenant-id"  # For Azure Databricks

      development:
        name: "Development Workspace"
        url: "https://dev.cloud.databricks.com"
        clientId: "databricks-dev-client-id"

    experimentalFeatures:
      # Force enable Databricks pane even without managed credentials
      databricksForceEnabled: true
```

**Note:** Databricks client secrets must be stored in the site secret vault with keys like `dev-client-secret-{clientId}`.

### Snowflake Integration

```yaml
spec:
  workbench:
    snowflake:
      accountId: "abc12345.us-east-1"
      clientId: "snowflake-oauth-client-id"
```

The Snowflake client secret must be stored in the site secret vault as `snowflake-client-secret`.

### DSN / ODBC Configuration

Mount ODBC data source configurations into sessions:

```yaml
spec:
  workbench:
    experimentalFeatures:
      # Key in the site secret containing odbc.ini content
      dsnSecret: "workbench-odbc-config"
```

The DSN file is mounted at `/etc/odbc.ini` in session pods.

**Example odbc.ini content:**

```ini
[PostgreSQL]
Driver = PostgreSQL
Server = postgres.example.com
Port = 5432
Database = analytics

[Snowflake]
Driver = Snowflake
Server = account.snowflakecomputing.com
Database = ANALYTICS
Schema = PUBLIC
```

---

## Session Customization

### Session Tolerations

Apply tolerations specifically to session pods (not the server):

```yaml
spec:
  workbench:
    # Tolerations for Workbench server pods
    tolerations:
      - key: "dedicated"
        operator: "Equal"
        value: "posit-products"
        effect: "NoSchedule"

    # Tolerations for session pods only
    sessionTolerations:
      - key: "dedicated"
        operator: "Equal"
        value: "workbench-sessions"
        effect: "NoSchedule"
      - key: "nvidia.com/gpu"
        operator: "Exists"
        effect: "NoSchedule"
```

### Session Node Selector

The server-level `nodeSelector` is inherited by sessions. Sessions use placement constraints from resource profiles for additional targeting.

### Session Environment Variables

Inject environment variables into all sessions:

```yaml
spec:
  workbench:
    experimentalFeatures:
      sessionEnvVars:
        - name: "R_LIBS_USER"
          value: "~/R/library"
        - name: "DATABASE_URL"
          valueFrom:
            secretKeyRef:
              name: db-credentials
              key: url
```

When Connect is enabled, the operator also sets `CONNECT_SERVER` in every session to the URL of the Site's Connect instance. If you set `CONNECT_SERVER` in `sessionEnvVars`, your value is kept.

### Session Service Account

Specify a custom service account for session pods:

```yaml
spec:
  workbench:
    experimentalFeatures:
      sessionServiceAccountName: "workbench-session-sa"
```

### Session Image Pull Policy

Control when session images are pulled:

```yaml
spec:
  workbench:
    experimentalFeatures:
      sessionImagePullPolicy: "Always"  # Always, IfNotPresent, Never
```

### Launcher Environment (PATH)

Customize the PATH for launcher sessions:

```yaml
spec:
  workbench:
    experimentalFeatures:
      launcherEnvPath: "/opt/R/4.3/bin:/opt/python/3.11/bin:/usr/local/bin:/usr/bin:/bin"
```

### Session Group Labels (OpenCost / Infracost)

The operator can watch Workbench session pods and automatically write one label per Entra group onto each pod, enabling per-group cost attribution in OpenCost or Infracost.

This is a **per-site setting** configured in `site.yaml` under `workbench.sessionLabels`. The controller is automatically enabled by PTD when any site has the block configured — no separate Helm flag or PTD infrastructure setting is needed.

#### How it works

When a session pod is created, the controller reads a configurable field from the pod (default: `spec.containers[0].args`), finds entries matching the configured regex, sanitizes them to valid Kubernetes label values, and patches numbered labels onto the pod:

```
user-group-1: entra_research_team
user-group-2: entra_data_science
```

A `posit.co/session-group-labels-injected: "true"` marker is added to prevent reprocessing. Labels are added within seconds of pod creation — no restart or webhook required.

Non-Entra group entries (e.g. `group_uuid` entries added by the container runtime) are silently skipped. If `--container-user-groups` is absent or contains no matching entries, the pod is marked as processed and left unchanged with no error.

#### Enabling

Add a `sessionLabels` block under `workbench` in `site.yaml`:

```yaml
# site.yaml
spec:
  workbench:
    sessionLabels:
      sourceField: "spec.containers[0].args"  # dot-path into pod spec; supports array index notation
      sourceKey: "--container-user-groups"     # flag name (args) or map key (annotations/labels)
      searchRegex: "_entra_[^ ,]+"            # only matching comma-separated entries become labels
      trimPrefix: "_"                          # stripped from the start of each matched value
```

All fields are optional — the defaults above cover the standard Workbench + Entra ID setup. PTD detects the block and enables the Helm flag automatically when you run `ptd ensure`.

#### Reprocessing existing pods

By default, already-processed pods (those with the marker label) are skipped. To force re-labeling of existing session pods — for example, after changing `searchRegex` or `trimPrefix` — set `reprocess: true`:

```yaml
sessionLabels:
  reprocess: true   # re-labels all existing session pods for this site immediately
```

Setting this flag causes the controller to re-enqueue all session pods for the site as soon as the Workbench CR is updated. When reprocessing, any previously written group labels are cleared before the new set is applied — so if the new config produces fewer matches, stale labels from the old run are removed. Set `reprocess` back to `false` (or omit it) once done.

#### Configuration reference

| Field | Default | Description |
|---|---|---|
| `sourceField` | `spec.containers[0].args` | Dot-path into the pod spec identifying the field with the comma-separated group list. Supports array index notation. |
| `sourceKey` | `--container-user-groups` | Flag name (for args slices) or map key (for annotations/labels) used to locate the group string within the resolved field. |
| `searchRegex` | `_entra_[^ ,]+` | Regex applied to each comma-separated entry; only matching entries produce labels. Max 256 characters. |
| `labelKeyPrefix` | `user-group-` | Prefix for numbered label keys (`user-group-1`, `user-group-2`, …). At most 30 labels are written per pod. |
| `trimPrefix` | `_` | Stripped from the start of each matched value before it becomes the label value. |
| `reprocess` | `false` | When `true`, re-labels already-processed pods (clearing stale group labels first) and re-enqueues existing session pods on Workbench CR changes. |

---

## Non-Root Execution Mode

Enable "maximally rootless" execution for better security:

```yaml
spec:
  workbench:
    experimentalFeatures:
      nonRoot: true
```

When enabled:
- Workbench launcher runs with `unprivileged=1`
- Custom supervisord configuration is deployed
- Secure cookie key file is relocated to `/mnt/secure/rstudio/`
- Launcher configuration is managed via mounted ConfigMaps

**Requirements:**
- Compatible Workbench image version
- Proper file permissions on mounted volumes

**Limitations:**
- Some features requiring root privileges may not work
- Not all Workbench functionality has been tested in non-root mode

---

## Experimental Features

The `experimentalFeatures` section contains advanced options subject to change:

```yaml
spec:
  workbench:
    experimentalFeatures:
      # Enable managed credential jobs
      enableManagedCredentialJobs: true

      # Non-root operation
      nonRoot: false

      # Privileged sessions (for Docker-in-Docker)
      privilegedSessions: false

      # Web server thread pool size (default: 16)
      wwwThreadPoolSize: 32

      # Session proxy timeout (default: 30 seconds)
      launcherSessionsProxyTimeoutSeconds: 60

      # Force admin UI even on Kubernetes
      forceAdminUiEnabled: true

      # Chronicle sidecar API key injection
      chronicleSidecarProductApiKeyEnabled: true

      # Superseded by probes.readiness.httpGet.path (see "Probes"); still works.
      # Override the readiness-probe HTTP path (default: /health-check).
      # The probe is unauthenticated, so the override must point to an
      # endpoint that does not require auth and returns 2xx-3xx; otherwise
      # the pod will never become ready.
      readinessProbePath: /ping
```

### Workbench API Settings

Enable the Workbench REST API:

```yaml
spec:
  workbench:
    apiSettings:
      workbenchApiEnabled: 1
      workbenchApiAdminEnabled: 1
      workbenchApiSuperAdminEnabled: 1
```

## Probes

`spec.workbench.probes` sets the startup, readiness and liveness probes of the Workbench server container. Each one is a standard Kubernetes probe that is **merged over the operator's default**: a field you set wins, a field you leave out keeps the default. The handler defaults to an HTTP GET on `/health-check` and the container's `http` port, so a probe can be as short as `periodSeconds: 10`. Setting `exec`, `tcpSocket` or `grpc` replaces the default handler. A number of 0 means "not set" (a probe cannot be given an `initialDelaySeconds` of 0 when the default is higher).

```yaml
spec:
  workbench:
    probes:
      startup:               # off unless set; default when set: period 10, failureThreshold 60 (about 10 minutes)
        failureThreshold: 90
      readiness:
        timeoutSeconds: 5
        failureThreshold: 6
      liveness:              # off unless set; default when set: delay 30, period 10, timeout 5, failureThreshold 6
        periodSeconds: 20
```

| Probe | Default |
|---|---|
| readiness | `initialDelaySeconds: 3`, `periodSeconds: 5`, `timeoutSeconds: 3`, `failureThreshold: 3` (unchanged from earlier releases) |
| liveness | not set. When you set it: delay 30, period 10, timeout 5, failureThreshold 6 |
| startup | not set. A startup probe that never succeeds restarts the container, so it is opt-in: a product that is running but never reports healthy (for example Workbench without a valid license answers 500 on `/health-check`) would otherwise be restarted every ten minutes instead of just staying not ready. |

Set `startup` when you set `liveness`. Without it a slow start can be killed by the liveness probe; the operator logs a warning when liveness is set without startup. A startup probe also lets readiness stay strict, because readiness and liveness only start once it has succeeded.

`experimentalFeatures.readinessProbePath` still works but is superseded: `probes.readiness.httpGet.path` wins when both are set. The startup and liveness probes use the same path.

---

## Example Configurations

### Minimal Development Setup

```yaml
apiVersion: core.posit.team/v1beta1
kind: Site
metadata:
  name: dev
  namespace: posit-team
spec:
  domain: dev.example.com

  secret:
    type: "kubernetes"
    vaultName: "dev-secrets"

  workbench:
    image: "ghcr.io/posit-dev/workbench:jammy-2024.12.0"
    license:
      type: FILE
      existingSecretName: license
      existingSecretKey: pw.lic
    auth:
      type: "password"
    createUsersAutomatically: true
```

### Production Multi-IDE Setup

```yaml
apiVersion: core.posit.team/v1beta1
kind: Site
metadata:
  name: production
  namespace: posit-team
spec:
  domain: posit.example.com

  secret:
    type: "aws"
    vaultName: "production-secrets"

  volumeSource:
    type: fsx-zfs
    volumeId: fsvol-abcdef123456
    dnsName: fs-abcdef123456.fsx.us-east-1.amazonaws.com

  workbench:
    image: "ghcr.io/posit-dev/workbench:jammy-2024.12.0"
    replicas: 3

    license:
      type: FILE
      existingSecretName: license
      existingSecretKey: pw.lic

    auth:
      type: "oidc"
      clientId: "workbench-prod"
      issuer: "https://idp.example.com"

    createUsersAutomatically: true
    adminGroups:
      - platform-admins
    adminSuperuserGroups:
      - workbench-superadmins

    defaultSessionImage: "ghcr.io/posit-dev/workbench-session:jammy-2024.12.0"
    extraSessionImages:
      - "ghcr.io/posit-dev/workbench-session:gpu-2024.12.0"

    nodeSelector:
      node-type: posit-products

    sessionTolerations:
      - key: "dedicated"
        operator: "Equal"
        value: "workbench-sessions"
        effect: "NoSchedule"

    vsCodeExtensions:
      - "ms-python.python"
      - "quarto.quarto"

    positronConfig:
      enabled: 1

    databricks:
      workspace:
        name: "Analytics Workspace"
        url: "https://analytics.cloud.databricks.com"
        clientId: "databricks-client"

    experimentalFeatures:
      resourceProfiles:
        default:
          name: "Small (1 CPU, 2GB)"
          cpus: "1"
          mem-mb: "2000"
        medium:
          name: "Medium (2 CPU, 4GB)"
          cpus: "2"
          mem-mb: "4000"
        large:
          name: "Large (4 CPU, 8GB)"
          cpus: "4"
          mem-mb: "8000"
        gpu:
          name: "GPU (4 CPU, 16GB, 1 GPU)"
          cpus: "4"
          mem-mb: "16000"
          nvidia-gpus: "1"
```

### GPU-Enabled Data Science Platform

```yaml
apiVersion: core.posit.team/v1beta1
kind: Site
metadata:
  name: ml-platform
  namespace: posit-team
spec:
  domain: ml.example.com

  workbench:
    image: "ghcr.io/posit-dev/workbench:jammy-2024.12.0"
    replicas: 2

    defaultSessionImage: "ghcr.io/posit-dev/workbench-session:ml-2024.12.0"
    extraSessionImages:
      - "ghcr.io/posit-dev/workbench-session:gpu-pytorch"
      - "ghcr.io/posit-dev/workbench-session:gpu-tensorflow"

    sessionTolerations:
      - key: "nvidia.com/gpu"
        operator: "Exists"
        effect: "NoSchedule"

    experimentalFeatures:
      resourceProfiles:
        cpu-small:
          name: "CPU Small"
          cpus: "2"
          mem-mb: "4000"
        cpu-large:
          name: "CPU Large"
          cpus: "8"
          mem-mb: "32000"
        gpu-single:
          name: "Single GPU"
          cpus: "4"
          mem-mb: "32000"
          nvidia-gpus: "1"
          placement-constraints: "node-type:gpu"
        gpu-multi:
          name: "Multi GPU"
          cpus: "8"
          mem-mb: "64000"
          nvidia-gpus: "4"
          placement-constraints: "node-type:gpu-multi"
```

---

## Troubleshooting

### Common Issues

#### Sessions Not Starting

1. **Check launcher logs:**
   ```bash
   kubectl logs -n posit-team deploy/<site-name>-workbench | grep -i launcher
   ```

2. **Verify session service account exists:**
   ```bash
   kubectl get sa <site-name>-workbench-session -n posit-team
   ```

3. **Check for pending session jobs:**
   ```bash
   kubectl get jobs -n posit-team -l posit.team/component=workbench-session
   ```

4. **Verify session image is pullable:**
   ```bash
   kubectl run test --image=<session-image> --rm -it --command -- echo "Success"
   ```

#### Authentication Failures

1. **Check OIDC configuration:**
   - Verify the issuer URL is accessible from the cluster
   - Confirm the client ID matches IdP configuration
   - Verify redirect URIs are configured in the IdP

2. **View authentication logs:**
   ```bash
   kubectl logs -n posit-team deploy/<site-name>-workbench | grep -i auth
   ```

3. **Verify secrets exist:**
   ```bash
   kubectl get secret <site-name>-workbench-config -n posit-team
   ```

#### Session Resource Issues

1. **Check resource profile configuration:**
   ```bash
   kubectl get configmap <site-name>-workbench -n posit-team -o yaml | grep -A 50 "launcher.kubernetes.resources.conf"
   ```

2. **Verify nodes have capacity:**
   ```bash
   kubectl describe nodes | grep -A 10 "Allocated resources"
   ```

3. **Check session pod events:**
   ```bash
   kubectl describe pod <session-pod-name> -n posit-team
   ```

#### Volume Mount Issues

1. **Verify the PVC exists and is bound:**
   ```bash
   kubectl get pvc -n posit-team | grep workbench
   ```

2. **Check volume permissions in the session:**
   ```bash
   kubectl exec -it <session-pod> -n posit-team -- ls -la /home
   ```

3. **Verify the storage class supports RWX:**
   ```bash
   kubectl get storageclass <storage-class-name> -o yaml
   ```

### Useful Commands

```bash
# List all Workbench resources
kubectl get workbench -n posit-team

# Describe Workbench configuration
kubectl describe workbench <site-name> -n posit-team

# View Workbench ConfigMap
kubectl get configmap <site-name>-workbench -n posit-team -o yaml

# Check session template ConfigMap
kubectl get configmap <site-name>-workbench-templates -n posit-team -o yaml

# List active sessions
kubectl get jobs -n posit-team -l posit.team/component=workbench-session

# View session logs
kubectl logs job/<session-job-name> -n posit-team

# Force restart Workbench
kubectl rollout restart deploy/<site-name>-workbench -n posit-team
```

### Log Levels

Enable debug logging for troubleshooting:

```yaml
spec:
  debug: true
  logFormat: json  # Optional: use JSON for log aggregation
```

Debug logging increases verbosity for:
- Launcher operations
- Authentication flows
- Session lifecycle events
- Database operations

---

## Related Documentation

- [Site Management Guide](product-team-site-management.md)
- [Adding Config Options](adding-config-options.md) - For contributors extending Workbench configuration
- [Posit Workbench Admin Guide](https://docs.posit.co/ide/server-pro/)
- [Kubernetes Job Launcher Documentation](https://docs.posit.co/ide/server-pro/integration/launcher-kubernetes.html)
