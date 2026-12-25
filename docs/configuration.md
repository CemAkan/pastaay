<p align="center">
  <img src="assets/conf_header.png" alt="Configuration Header">
</p>

The `pastaay.yaml` file is the heart of the chaos engine. The configuration supports global protection rules, granular targeting, dual-casing normalization guards, and case-insensitive policy matching.

## Global Settings

These settings govern the overall behavior of the Pastaay engine and protect your application during critical startup phases and standard operations.

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `version` | `int` | **Yes** | Configuration schema version (currently `1`). |
| `warmup_duration` | `string` | No | Time to wait after boot before injecting any chaos (e.g., `"10s"`). Prevents crash-loops during container initialization. |
| `enable_default_ignored` | `bool` | No | Automatically bypasses chaos for critical setup DDLs (e.g., `CREATE`, `DROP`, `createIndexes`). |
| `ignored_commands` | `map` | No | Custom map of protocols and commands to explicitly protect from fault injection. |


---

## Engine Integrity Guard

The engine validates up to 1,024 policies per configuration. Warm-up is measured from manager startup and cannot exceed 24 hours.

However, to prevent the chaos engine *itself* from crashing due to malformed payloads or causing collateral infrastructure damage, it enforces strict structural validation before any memory swap occurs:

* **Input limits:** Files are limited to 5 MiB. The webhook reads at most 1 MiB and the ConfigMap poller reads up to 5 MiB of the API response.
* **Metric labels:** Tags are capped at 64 bytes. Limit the number of distinct selectors separately.
* **Logical Sanity:** Rejects negative probabilities, negative durations, and negative resource allocations.
* **Protocol Sanity:**
    * **HTTP:** Error codes must be within the valid `100-599` range.
    * **gRPC:** Status codes must follow the official Google RPC specification (`0-16`).
    * **SQL:** Targets are pre-compiled as regex; invalid regex patterns are rejected instantly to prevent runtime panics.

* **Atomic Rollback:** If any single policy within a batch payload fails structural validation, the entire payload is rejected using `errors.Join`, maintaining the engine's last-known-good state.

---

## Deep Dive: Customizing `ignored_commands` & Anti-Bypass

### Crucial Matching Rules:

* **Case:** Exclusion prefixes use case-insensitive ASCII matching. Redis key selectors preserve case.
* **SQL Stripping**: The engine strips all standard SQL delimiters, including parentheses `()` and semicolons `;`. A query like `(SELECT 1);` securely matches `SELECT 1` in your policies.
* **Slash normalization:** Exclusions ignore leading slashes. `/metrics` excludes `/metrics/live` but leaves `/metrics_billing` eligible.

### Complete Map Example:

```yaml
version: 1
enable_default_ignored: true
ignored_commands:
  sql:
    - "SELECT 1"      # Protects database health check pings
    - "EXPLAIN"       # Protects query planners
  mongo:
    - "ping"
    - "buildInfo"
  redis:
    - "PING"
    - "AUTH"
  kafka:
    - "heartbeat"     # Topic name
policies: []
```

---

## Policy Structure & Unified Schema Matrix

Policy decoding accepts snake_case and camelCase. The operator exposes only the fields listed in its CRD. A dash marks local-only fields.

| Local Config Key (`snake_case`) | K8s Operator Key (`camelCase`) | Data Type | Required | Operational Field Description |
| --- | --- | --- | --- | --- |
| `name` | — | `string` | No | Optional policy name. Kubernetes uses `metadata.name` for resource identity. |
| `type` | `type` | `string` | **Yes** | Targeting protocol stack. Supported values: `http`, `sql`, `grpc`, `redis`, `mongo`, `kafka`, `rabbitmq`, `resource`. |
| `target` | `target` | `string` | **Yes** | Endpoint, route, topic, or specific query pattern to target. Redis keys preserve case. |
| `latency_chance` | `latencyChance` | `float64` | No | Activation probability (0.0 to 1.0) for injecting latency delays. |
| `latency_duration` | `latencyDuration` | `string` | No | **Protocols:** Request delay duration (e.g., `"500ms"`). <br><br> **Resource:** Total attack execution window before automatic Amnesia cleanup (e.g., `"15s"`). |
| `error_chance` | `errorChance` | `float64` | No | Activation probability (0.0 to 1.0) for injecting synthetic faults or errors. |
| `error_code` | `errorCode` | `int` | No | Custom status code. **Applies to type: `http` (100-599) or `grpc` (0-16) only.** |
| `error_body` | `errorBody` | `string` | No | Payload diagnostic message or error string returned downstream during active faults. |
| `drop_connection` | `dropConnection` | `bool` | No | Reject new SQL, MongoDB or Redis connections for global targets. In broker consumers, request omission on an error hit. |
| `match_headers` | — | `map` | No | Key-value mapping for fine-grained application context filtering (e.g., targeting specific User-Agents or tokens). |
| `throttle_threshold` | — | `int` | No | CPU intensity limit (SHA-256 rounds per context loop). Effective loop maximum and default are 1,024. |
| `ram_chunk_mb` | — | `int` | No | Physical allocation block size (MB) for forcing host memory page-forcing. |
| `ram_interval` | — | `string` | No | Wait interval frequency between sequential physical memory allocations (e.g., `"1s"`). |
| `stream_roll_mode` | — | `string` | No | `stream` or `per-call` pins the first decision. Empty, `message` and `per-frame` sample per message. |
| N/A | `duration` | `string` | No | **Operator specific.** Total timeout before triggering expiry reconciliation. |

---

### Fault Diagnosis (Validation Rules)

Pastaay maintains absolute stability by enforcing structural rules upon payload ingestion. If a policy violates these constraints, it is rejected entirely.

| Logic | Rule | Reason for Rejection |
| --- | --- | --- |
| **Probability** | 0.0 <= chance <= 1.0 | Strict adherence to probability theory constraints. |
| **Duration** | 0 to 1h | Applies to latency and RAM interval. |
| **Resources** | 0–4,096 MiB per chunk | Threshold must be between 0 and 10,000,000. |
| **HTTP Spec** | 100–599 or 0 | Zero selects the default 500. |
| **gRPC Spec** | 0 <= code <= 16 | Codes must follow the official Google gRPC status specification. |
| **SQL Regex** | Must be valid Regex | Invalid regex strings prevent query matching and fail compilation. |

> Blank targets, NaN probabilities and conflicting values for one canonical HTTP header are rejected.

---

## Observability & Labels

Pastaay exposes counters for instrumented faults. For granular filtering in Grafana, use the `protocol:target` format.

> The combined tag is capped at 64 bytes. Redis selectors omit keys, so `get:A` and `get:B` share `redis:get`.

| Protocol | Label Example | Target Logic |
| --- | --- | --- |
| **HTTP** | `http:/api/v1/login` | Normalized URI path. |
| **SQL** | `sql:database` | Global identifier or query-specific regex match. |
| **gRPC** | `grpc:/pb.Svc/Method` | Full gRPC method name. |
| **Kafka** | `kafka:topic_name` | Exact Kafka topic name. |
| **RabbitMQ** | `rabbitmq:routing_key` | Routing key. |
| **Redis** | `redis:get` | Verb, verb plus exact first key, or `all`. Metric tags omit keys. |

### Remote Control Health Metrics

| Metric | Type | Labels | Description |
| --- | --- | --- | --- |
| `pastaay_remote_sensor_status` | Gauge | `sensor` | `1.0`: Healthy/Connected. `0.0`: Disconnected or Invalid Payload parsing error. |

---

## Target Types & Granular Fault Behavior

How Pastaay interprets faults depends entirely on the `type` declaration of the policy.

### 1. HTTP Chaos (`type: "http"`)

* **Target Format:** URL Path (e.g., `/api/v1/users` or `/api/*` for wildcards).
* **Fault Behavior:** Uses `error_code` for HTTP Status. Uses `error_body` for JSON response. Defaults to `500 Internal Server Error` if omitted.

### 2. SQL Chaos (`type: "sql"`)

* **Target Format:** `"database"`, `"all"`, or Granular Queries (e.g., `"INSERT INTO users"`).
* **Fault Behavior:** Simulates native `database/sql` driver errors or execution delays. *Note: `drop_connection` will only trigger if the target is explicitly global (`"all"` or `"database"`) to prevent accidental localized connection pool exhaustion.*

### 3. MongoDB Chaos (`type: "mongo"`)

* **Target Format:** Specific command (e.g., `"insert"`, `"find"`) or `"all"`.
* **Fault behavior:** The command monitor can delay execution and record an error event. It cannot fail a started command. The explicit `WrapClient` path can reject `RunCommand` before dispatch with target `runCommand` or `all`.

### 4. gRPC Chaos (`type: "grpc"`)

Unlike request-response protocols, long-lived gRPC streams require deterministic consistency to avoid breaking application-level state machines.

The `stream_roll_mode` configuration dictates when the Chaos Engine "rolls the dice":

* **`stream` or `per-call`** caches the first matching decision for each policy hash on the stream.
* **`message`, `per-frame` or omitted** evaluates the rule on each SendMsg and RecvMsg.

**FNV-1a Fingerprinting:**
An unchanged policy hash reuses its stream decision. Changing the rule can produce a new decision after reload.

### 5. Redis Chaos (`type: "redis"`)

* **Target:** `all`, a case-insensitive verb or `get:discount:VIP`. The text after the first colon matches the first argument exactly, including case. Use verb-only matching for commands with subcommands or multiple keys.
* **Fault behavior:** To simulate a cache miss set `error_body: "redis: nil"` and a positive `error_chance`. Only GET, HGET and ZSCORE can return synthetic misses. A read-only pipeline containing only those verbs sends the unmatched commands and returns `redis.Nil` unless a real error takes precedence. Other errors and any targeted fault error in a mixed or transactional pipeline abort the entire batch before dispatch. Check Exec and each command. Each policy samples once per batch.

### 6. Kafka Chaos (`type: "kafka"`)

* **Target Format:** Kafka Topic Name (e.g., `"user_events"`, `"orders"`), or `"all"`.
* **Fault behavior:** On an error hit the consumer middleware returns a synthetic error or a silent drop if `drop_connection` is enabled. The application owns offset commits.

### 7. RabbitMQ Chaos (`type: "rabbitmq"`)

* **Target Format:** Routing key (e.g., `"payment.processed"`), or `"all"`.
* **Fault behavior:** The consumer decides how to acknowledge or retry a delivery. Non-string header values are formatted before comparison.

### 8. Resource Chaos (`type: "resource"`)

`MonitorAndTrigger` checks resource policies every two seconds.

* **Target Format:** Use `"host"` or `"system"`.
* **Runtime:** Positive `latency_duration` starts CPU work. A positive `ram_chunk_mb` starts RAM allocation, which continues until cancellation if no duration is set.
* **Cleanup:** Workers share a 4,096 MiB allocation limit. Releasing references and requesting garbage collection does not guarantee an immediate RSS drop.

---

## Cascading Rules

HTTP rules run in order. A delay can be followed by another matching rule. If one rule selects both latency and error, the error wins. Cancellation during the delay skips the handler.

---

## Hot-Reloading: Amnesia-Proof Daemon

Pastaay is heavily hardened against the "Linux File-Save Amnesia" bug. Standard editors (Vim, Nano) and deployment pipelines often delete the original file inode during a save operation, which breaks standard filesystem watchers.

* **Recovery**: Pastaay natively traps `Rename/Remove` filesystem events.
* **Re-attachment:** The watcher debounces events for 300 ms and retries attachment up to ten times.

---

## Kubernetes Native Configuration (CRD) & Reference Models

The following examples express the same Redis delay through a file and a Kubernetes resource.

### Blueprint A: Local Standalone Configuration (`pastaay.yaml`)

```yaml
version: 1
policies:
  - name: "redis-cache-jitter"
    type: "redis"
    target: "get"
    latency_chance: 0.5
    latency_duration: "200ms"
    drop_connection: false

```

### Blueprint B: Cloud-Native Custom Resource Manifest (`ChaosPolicy` CRD)

```yaml
apiVersion: chaos.pastaay.io/v1
kind: ChaosPolicy
metadata:
  name: redis-cache-jitter
spec:
  type: "redis"
  target: "get"
  latencyChance: 0.5
  latencyDuration: "200ms"
  dropConnection: false

```

---

### Spec Field Mapping

The CRD supports the subset listed in the schema matrix. Use camelCase for its spec.

**Operator-Specific Fields:**

* `duration` is measured from `status.lastAppliedTime`. After acknowledgement of the remaining set, the operator marks the object Expired. Invalid or nonpositive durations leave it without a timer.

<br>

<p align="center">
  <img src="assets/common_footer.gif" alt="Pastaay Bottom Banner">
</p>
