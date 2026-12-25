<p align="center">
  <img src="assets/remote_header.gif" alt="Remote Control Header">
</p>

Pastaay is designed to operate in highly distributed, Tier-1 enterprise environments. Relying solely on local `pastaay.yaml` file modifications is fundamentally incompatible with ephemeral infrastructure and massive Kubernetes fleets.

**Remote Control Sensors** replace a running manager’s configuration. A later update from any enabled writer can overwrite the previous set.

All inputs are validated before publication. Size limits and acknowledgement behavior depend on the transport.

---

## Authenticated HTTP Webhook (AWS FIS & CI/CD)

The webhook sensor exposes a dedicated HTTP endpoint to accept chaos policies on the fly. This is the primary integration point for CI/CD pipelines (e.g., GitHub Actions, GitLab CI) and Cloud Fault Injection tools like AWS FIS.

### Security & Memory Guards
Exposing an endpoint inherently introduces attack vectors. Pastaay mitigates these natively:
* **Token verification:** The handler compares `X-Pastaay-Token` with the configured value using `crypto/subtle.ConstantTimeCompare`. A mismatch returns 401. A missing server token returns 503 unless development access is enabled.
* **Body size:** The webhook reads at most 1 MiB. Check total size before sending. Syntax and alias errors return 400, validation errors 422.

### Integration
Extract your shared secret from a secure environment variable and wire it to the handler:

```go
import (
    "os"
    "net/http"
    "github.com/CemAkan/pastaay/pkg/config"
)

// Inside your main function or admin server setup:
adminMux := http.NewServeMux()
webhookToken := os.Getenv("PASTAAY_WEBHOOK_TOKEN")

adminMux.HandleFunc("/chaos/webhook", config.WebhookHandler(webhookToken, cfgManager.Update))
http.ListenAndServe("127.0.0.1:2112", adminMux)

```

### Usage

Send a POST request with your YAML/JSON policy, passing the secret in the `X-Pastaay-Token` header:

```bash
curl -X POST -H "Content-Type: application/yaml" \
     -H "X-Pastaay-Token: <YOUR_SECRET_TOKEN>" \
     --data-binary @my-chaos-policy.yaml \
     http://localhost:2112/chaos/webhook

```

**JSON Acknowledgment (ACK):** The engine evaluates the payload synchronously and returns a detailed status.

```json
{
  "status": "success",
  "message": "Applied"
}

```

---

## Redis PubSub

Connected subscribers receive the published document. Offline subscribers can miss it. Verify each replica separately.

### Integration

```go
import "github.com/CemAkan/pastaay/pkg/config"

channel := "pastaay:chaos:policies"
err := config.WatchRedisPubSub(ctx, redisClient, channel, &wg, cfgManager)

```

### Usage & Asynchronous Telemetry

Publish the raw YAML string to the configured Redis channel:

```bash
redis-cli PUBLISH pastaay:chaos:policies "version: 1
policies:
  - name: 'db-kill-switch'
    type: 'sql'
    target: 'all'
    drop_connection: true"

```

**Asynchronous Feedback Loop (ACK):**
When an instance receives a PubSub command, it must report its status back to the control plane. However, waiting for network I/O during an ACK could block the subscription thread.

The subscriber sends `success`, `error` or `rejected` on `<channel>:ack` in a goroutine with a two-second timeout. Subscribe before publishing. ACKs carry neither instance ID nor revision.

---

## Kubernetes ConfigMap Native Watcher

The watcher makes an HTTPS GET to the Kubernetes API using the pod service account. Grant get permission on the selected ConfigMap.

The watcher reads the mounted namespace and CA at startup and refreshes the token on each poll. Polling intervals below one second are raised to one second.

### Integration

```go
import "github.com/CemAkan/pastaay/pkg/config"

// Polls the ConfigMap 'pastaay-config' every 10 seconds securely
configMapName := "pastaay-config"
configMapKey := "pastaay.yaml"
err := config.WatchK8sConfigMap(ctx, configMapName, configMapKey, 10*time.Second, cfgManager)
```

**Stream Decoding:** To parse potentially massive ConfigMaps without causing GC spikes, the watcher bypasses `io.ReadAll` entirely. It streams the TCP response directly into the JSON decoder using a 5 MiB bounded reader.

### Usage

When you apply a change via `kubectl edit configmap pastaay-config`, the engine detects the `resourceVersion` mutation and executes an atomic memory hot-swap automatically.

---

## The Structural Validation Guard

The manager validates each candidate before replacing the published snapshot.

The engine actively prevents self-corruption by scanning for structural anomalies:

* **Logical Integrity:** Rejects negative durations, negative memory chunks, and out-of-bounds probabilities.
* **Protocol Sanity:** Validates HTTP/gRPC status codes against protocol standards.
* **Regex Compilation:** Pre-compiles SQL target strings to ensure valid regex syntax.

**Error Aggregation & Atomic Rollbacks:**
Validation aggregates errors using `errors.Join`. An invalid update leaves the previous configuration active. Correct an invalid ConfigMap by publishing a new resource version.

<br>

<p align="center">
  <img src="assets/common_footer.gif" alt="Pastaay Bottom Banner">
</p>
