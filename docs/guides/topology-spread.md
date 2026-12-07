# Topology Spread Constraints

Use `topologySpreadConstraints` to control how a product's server pods are spread across failure domains such as zones, nodes, or CPU architectures. The field is a standard Kubernetes [pod topology spread constraint](https://kubernetes.io/docs/concepts/scheduling-eviction/topology-spread-constraints/) list.

## Where to set it

Set it on the product in the Site. The operator copies it to the product resource and into the server pod template.

| Site field | Applies to |
|------------|-----------|
| `spec.connect.topologySpreadConstraints` | Connect server Deployment |
| `spec.workbench.topologySpreadConstraints` | Workbench **server** Deployment only (not sessions) |
| `spec.packageManager.topologySpreadConstraints` | Package Manager Deployment |
| `spec.chronicle.topologySpreadConstraints` | Chronicle StatefulSet |
| `spec.flightdeck.topologySpreadConstraints` | Flightdeck Deployment |

If the field is unset or empty, nothing is rendered and existing installs are unchanged.

## What the operator fills in

For each constraint, the operator adds two things when you leave them out:

- **`labelSelector`**: matches the pods of that one component, using its `app.kubernetes.io/instance` and `posit.team/site` labels (the same selector the pod anti-affinity uses). Without a selector, Kubernetes would count no pods and the constraint would do nothing. A label you list in your own `matchLabelKeys` is left out of this selector, because the API server rejects a key that appears in both. If you list both labels, the selector is empty (it matches every pod in the namespace) and relies on `matchLabelKeys` to narrow it, which needs Kubernetes 1.27 or later (where `MatchLabelKeysInPodTopologySpread` is on by default).
- **`matchLabelKeys`**: set to `["pod-template-hash"]` for Deployments, so pods from old ReplicaSets are not counted while a rollout is in progress. This is not set for Chronicle (a StatefulSet, which has no `pod-template-hash` label), and it is skipped if your own `labelSelector` already uses `pod-template-hash` (the API server rejects that overlap).

If you set `labelSelector` or `matchLabelKeys` yourself, the operator keeps your values as they are.

## Example: spread across architectures

```yaml
apiVersion: core.posit.team/v1beta1
kind: Site
metadata:
  name: main
  namespace: posit-team
spec:
  connect:
    topologySpreadConstraints:
      - maxSkew: 1
        topologyKey: kubernetes.io/arch
        whenUnsatisfiable: DoNotSchedule
        minDomains: 2
  packageManager:
    topologySpreadConstraints:
      - maxSkew: 1
        topologyKey: kubernetes.io/arch
        whenUnsatisfiable: DoNotSchedule
        minDomains: 2
```

### Why `minDomains: 2` matters

Kubernetes only counts domains that currently have eligible nodes. Without `minDomains`:

- If only one architecture has eligible nodes right now, there is just one domain, so `maxSkew: 1` is always satisfied. **Both replicas land on that architecture, and nothing tells you.**

With `minDomains: 2` (and `whenUnsatisfiable: DoNotSchedule`):

- If fewer than two architectures have eligible nodes, the extra replica stays `Pending` until a node of the other architecture is available. This is visible, and it is usually what you want when the goal is to survive losing one architecture.

`minDomains` is only valid with `whenUnsatisfiable: DoNotSchedule`.

## Requirements for multi-architecture spreading

- Every image the pod runs must be multi-architecture. That includes sidecars (for example the Chronicle agent) and init containers.
- Do not pin one architecture with `nodeSelector` (for example `kubernetes.io/arch: amd64`). The selector and the spread constraint would conflict, and pods would never reach the other architecture.
- Workbench: only the server pods are spread. Session pods are not affected by this field, so session images and session scheduling are configured separately (see [Workbench Configuration](workbench-configuration.md)).

## Verifying

```bash
kubectl get deployment -n posit-team <site>-connect \
  -o jsonpath='{.spec.template.spec.topologySpreadConstraints}'
kubectl get pods -n posit-team -l app.kubernetes.io/instance=<site>-connect -o wide
```

See the [API Reference](../api-reference.md) for the field on each spec.
