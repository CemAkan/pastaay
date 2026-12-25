<p align="center">
  <img src="assets/operator_header.png" alt="Operator Header">
</p>

# Pastaay Kubernetes Operator

The **Pastaay Kubernetes Operator** extends the Kubernetes API by introducing the `ChaosPolicy` Custom Resource Definition (CRD). It acts as an autonomous bridge between the Kubernetes Control Plane and the Pastaay Chaos Engine, enabling DevOps and SRE teams to orchestrate chaos experiments using native Kubernetes manifests and GitOps workflows (e.g., ArgoCD, Flux).

---

## 1. Architectural Overview

Pastaay is built with a decoupled architecture. The core Chaos Engine operates directly alongside your application datastores and message brokers, while the **Pastaay Operator** lives in the Kubernetes control plane.

The reconciler sends all non-expired, non-deleting policies from one configured namespace as a single JSON document. Each successful update replaces the responding engine’s configuration.

```mermaid
sequenceDiagram
    participant User as SRE / CI Pipeline
    participant K8s as K8s API Server
    participant Op as Pastaay Operator
    participant Engine as Pastaay Engine (:2112)

    User->>K8s: kubectl apply -f chaospolicy.yaml
    K8s->>Op: Trigger Reconcile Event
    Op->>Op: Collect active specs in scope
    Op->>Engine: POST /chaos/webhook (Wrapped JSON Payload)
    Engine-->>Op: 200 OK (Acknowledged)
    Op->>K8s: Update Resource Status (Phase: Applied)

```

---

## 2. The ChaosPolicy Custom Resource (CRD)

A `ChaosPolicy` allows you to define targeted fault injections declaratively.

### Anatomy of a ChaosPolicy

Below is an example of a policy designed to inject a 50% error rate into eligible SQL statements:

```yaml
apiVersion: chaos.pastaay.io/v1
kind: ChaosPolicy
metadata:
  name: k8s-db-attack
  namespace: default
spec:
  type: sql
  target: database
  errorChance: 0.5
  errorBody: "K8s Operator Injected Error"

```

### Supported Specification Fields

| Field | Type | Description |
| --- | --- | --- |
| `type` | **Required** | The protocol to target (`http`, `sql`, `grpc`, `redis`, `mongo`, `kafka`, `rabbitmq`, `resource`). |
| `target` | **Required** | The specific endpoint, query, or topic to target. Use `"all"` for global scope. |
| `latencyChance` | Optional | Float (0.0 to 1.0). Probability of introducing a delay. |
| `latencyDuration` | Optional | Go time duration string (e.g., `"500ms"`, `"2s"`). |
| `errorChance` | Optional | Float (0.0 to 1.0). Probability of injecting a synthetic error. |
| `errorCode` | Optional | Integer. Custom status code for HTTP or gRPC (e.g., `503`, `14`). |
| `errorBody` | Optional | String. Custom payload returned during an error. |
| `dropConnection` | Optional | Boolean. Can reject new driver connections or signal a broker drop. |
| `duration` | Optional | Experiment duration from first application, for example `45s`. |

---

## 3. Installation & Deployment

Run the following commands from the repository root with Go 1.25.7 or newer, Make, kubectl and a disposable test cluster.

### Step 3.1: Install the CRDs

First, register the `ChaosPolicy` Custom Resource Definition with your cluster:

```bash
make -C operator install
```

### Step 3.2: Configure the Engine Endpoint

The Operator needs to know where the Pastaay Engine's webhook is located. This is managed via the `PASTAAY_ENGINE_URL` environment variable.

* **For Local Development (make run):**
  If your engine is running locally on port 2112:

```bash
export PASTAAY_ENGINE_URL="http://localhost:2112/chaos/webhook"
```

* **For In-Cluster Deployment:**
  Set `PASTAAY_ENGINE_NAMESPACE` to the policy namespace (default `default`). The webhook defaults to `http://pastaay-engine.<namespace>.svc.cluster.local:2112/chaos/webhook`. Overriding its URL does not change the namespace. Supply `PASTAAY_WEBHOOK_TOKEN` from a Secret matching the engine.

### Step 3.3: Run the Operator

**To run locally (outside the cluster for debugging):**

```bash
make -C operator run
```

**To deploy inside the cluster:**
Build the docker image and push it to your registry, then deploy via Kustomize:

```bash
make -C operator docker-build docker-push IMG="${IMG:?Set the operator image}"
make -C operator deploy IMG="${IMG:?Set the operator image}"
```

---

## 4. Validating Chaos Execution

Once the operator is running, apply a policy to the cluster:

```bash
kubectl -n "${PASTAAY_ENGINE_NAMESPACE:-default}" apply -f operator/config/samples/chaos_v1_chaospolicy.yaml
```

Check the status of your policy. The Operator natively updates the status subresource to confirm successful synchronization with the Pastaay Engine.

```bash
kubectl -n "${PASTAAY_ENGINE_NAMESPACE:-default}" get chaospolicy k8s-db-attack -o yaml
```

**Expected Output (Truncated):**

```yaml
status:
  lastAppliedTime: "2026-05-15T12:00:00Z"
  phase: Applied
```

Applied records an HTTP 200 from one engine. Verify each replica separately. A positive duration starts at first application. Editing a policy does not restart that clock. Expiry sends the remaining set and marks the object Expired after acknowledgement. Invalid durations are logged and do not schedule expiry.

---

## 5. Security & Isolation

The manager deployment and policy namespace are separate settings.

* **Namespaced execution:** The default deployment uses `operator-system`. Reconciliation is filtered by `PASTAAY_ENGINE_NAMESPACE`.
* **RBAC:** The supplied ClusterRole grants access to policies and their status. Review bindings separately from the namespace filter.

---

## 6. Chaos Deletion Lifecycle & Finalizer Guard

Set `PASTAAY_ENGINE_NAMESPACE` (default `default`) for each engine. Reconcile outstanding resources before changing the namespace.

To prevent "Zombie Chaos States" where a policy is removed from the Kubernetes cluster but remains active inside the application runtime, the Pastaay Operator utilizes a native Kubernetes **Finalizer** (`chaos.pastaay.io/finalizer`).

### The Safe Eviction Sequence:

1. **Deletion Interception:** When `kubectl delete chaospolicy <name>` is executed, Kubernetes blocks the immediate hard-deletion and sets a `deletionTimestamp`.
2. **Resync:** Post the remaining live policies from the configured engine namespace. Only the last removal sends an empty array.
3. **Engine response:** When the engine returns HTTP 200 for the remaining set, the operator removes its finalizer.
4. **Deletion:** Kubernetes can delete the object once all finalizers clear. One acknowledgement covers the responding engine only.

---

## 7. Verification & Smoke Testing

Follow these steps to verify both the dual-casing hybrid engine and the finalizer synchronization layer in your environment:

### Step 7.1: Inject camelCase Manifest (Verify Hybrid Parser)

From the repository root, use the sample only in an isolated test namespace managed by this operator. It injects SQL errors with probability 0.5.

```bash
kubectl -n "${PASTAAY_ENGINE_NAMESPACE:-default}" apply -f operator/config/samples/chaos_v1_chaospolicy.yaml
```

* The finalizer remains in place on a failed POST. Restore the engine endpoint to complete rollback.

### Step 7.2: Delete the sample and check rollback

Terminate the ongoing chaos experiment by dropping the custom resource:

```bash
kubectl -n "${PASTAAY_ENGINE_NAMESPACE:-default}" delete chaospolicy k8s-db-attack --timeout=60s
```

Deletion can block if the engine cannot acknowledge the new policy set. The operator retries after 30 seconds. Check the engine URL, namespace and webhook response before retrying the experiment. Verify the remaining policies on each replica.



<br>

<p align="center">
  <img src="assets/common_footer.gif" alt="Pastaay Bottom Banner">
</p>
