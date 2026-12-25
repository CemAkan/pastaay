<p align="center">
  <img src="assets/arch_header.gif" alt="Architecture Header"/>
</p>

Welcome to the engine room. This document outlines the core design decisions, memory management strategies, and deep OS/compiler integrations that allow the chaos engine to inject faults into high-throughput microservices without becoming a bottleneck.

---

## Architecture Flow

The manager publishes policy snapshots for request handlers. Each interceptor evaluates its own candidates.

```mermaid
graph LR
%% ==========================================
%% 1. LEFT COLUMN: SOURCES (Control, Host, FS)
%% ==========================================
    subgraph CP ["CONTROL PLANE"]
        direction TB
        WC["<b>Web Console</b><br/>(Visual Builder & UI)"]
        OP["<b>Pastaay Operator</b><br/>(K8s CRD Controller)"]
        CTL["<b>pastaayctl</b><br/>(CLI Orchestrator)"]
    end

    subgraph HOST ["HOST ENVIRONMENT"]
        direction TB
        D["HTTP / gRPC Service"]
        A["Kafka / RabbitMQ Consumer"]
        B["Database/SQL Client"]
        C["Redis/Mongo Client"]
        H["<b>OS Resources (CPU/RAM)</b>"]
    end

    subgraph FS ["FILE SYSTEM / LOCAL"]
        direction TB
        F1["pastaay.yaml"]
        F2["Amnesia-Proof Watcher"]
    end

%% Invisible links to force vertical stacking on the left
    CTL ~~~ D
    H ~~~ F1

%% ==========================================
%% 2. MIDDLE COLUMN: PASTAAY ENGINE
%% ==========================================
    subgraph PE ["PASTAAY ENGINE"]
        direction TB

        subgraph IL ["INTERCEPTOR LAYER"]
            direction TB
            I4["HTTP and gRPC middleware"]
            I4 ~~~ I1
            I1["Broker Middleware<br/>(Metadata Extraction)"]
            I1 ~~~ I2
            I2["SQL Driver Wrapper<br/>(Evasion Shield)"]
            I2 ~~~ I3
            I3["NoSQL Monitor/Hook<br/>(Command Intercept)"]
            I3 ~~~ I5
            I5["<b>Resource Sabotage Trigger</b>"]
        end

        subgraph CE ["CORE EVALUATOR & TRACING"]
            direction TB
            E1{"Protocol policy lookup"}
            subgraph CE_RES ["Resource Sabotage Units"]
                E4["<b>CPU Burner</b><br/>CPU work"]
                E5["<b>RAM Leaker</b><br/>Page-Forcing"]
            end
            E2["math/rand/v2"]
            E3["Context Delayer"]

            T1(("<b>OpenTelemetry</b><br/>Batch Processor"))

            E1 <--> E2
            E1 --> E3
            E1 -.->|StartSpan| T1
            E3 -.->|EndSpan| T1
        end

        subgraph MC ["MEMORY & CONFIGURATION"]
            direction TB
            M1[("(Config Manager)")]
            M2["atomic.Pointer[T]"]
        end
    end

%% ==========================================
%% 3. RIGHT COLUMN: OBSERVABILITY
%% ==========================================
    subgraph OBS ["EXTERNAL OBSERVABILITY"]
        direction TB
        O1["Prometheus (Metrics)"]
        O2["Jaeger/Zipkin (Traces)"]
    end

%% ==========================================
%% RELATIONSHIPS & ARROWS
%% ==========================================

%% Control Plane to Engine (Clean Routing)
    WC ==>|Webhook| M1
    OP ==>|Webhook| M1
    CTL ==>|Webhook| M1
    CTL ==>|Redis PubSub| M1

%% Application Traffic to Interceptors
    D -.-> I4
    A -.-> I1
    B -.-> I2
    C -.-> I3
    I5 ==>|Intensity| E4
    I5 ==>|Chunk/Interval| E5

%% Interceptors to Evaluator
    I4 & I1 & I2 & I3 --> E1

%% Evaluator reads Memory
    E1 ==>|Reads| M2

%% Sabotage to Host Resources
    E4 & E5 -.->|Sabotage| H

%% File System to Memory
    F1 --> F2
    F2 --> M1
    M1 ==>|Publishes| M2

%% Telemetry to Observability
    T1 ===>|gRPC / OTLP| O2
    CE ===>|Metrics| O1

%% ==========================================
%% STYLING
%% ==========================================
    classDef interceptor fill:#f9f5d7,stroke:#b57614,stroke-width:2px,color:#3c3836;
    classDef evaluator fill:#d3e8e1,stroke:#076678,stroke-width:2px,color:#3c3836;
    classDef memory fill:#e2d3e8,stroke:#8f3f71,stroke-width:2px,color:#3c3836;
    classDef filesystem fill:#d5e8d3,stroke:#427b58,stroke-width:2px,color:#3c3836;
    classDef observability fill:#f2e5bc,stroke:#d65d0e,stroke-width:2px,color:#3c3836;
    classDef control fill:#d3e8f9,stroke:#20639b,stroke-width:2px,color:#3c3836;

    class I1,I2,I3,I4,I5 interceptor;
    class E1,E2,E3,E4,E5,T1 evaluator;
    class M1,M2 memory;
    class F1,F2 filesystem;
    class O1,O2 observability;
    class CTL,OP,WC control;
```
---
The Web Console and Resilience Probe architecture is documented in detail at **[docs/web_console.md](web_console.md)**, including Mermaid diagrams for the probe proxy flow, API endpoint reference, and diagnostic field documentation.

---

## 1. Core Policy Logic & Security Guards

### Atomic Map Swap & Deterministic Evaluation

The manager prepares protocol indexes, SQL expressions and canonical headers on update. An atomic pointer publishes the complete snapshot. Treat returned policy slices as read-only. Warm-up is measured from manager startup, with a completion flag per snapshot. A gRPC stream can reuse a pinned decision for an unchanged policy hash.

### Security Evasion Shields

The engine includes multiple normalization layers to prevent chaos bypasses:

* **Slash normalization:** Exclusion checks skip leading slashes. HTTP target matching still uses the request path.
* **SQL Delimiter Stripping:** Cleans standard SQL delimiters like `()`, `;`, and trailing whitespace. A query like `(SELECT 1);` is correctly identified for ignore-list matching.

### Probability sampling

Probability checks use the concurrent package functions in `math/rand/v2`. The selected generator is a runtime detail. The seeded generator in the benchmark controls run order only.

### Metric Cardinality Protection
Metric labels are capped at 64 bytes. Redis rules use the command verb without the key. Limit the number of distinct targets separately.

---

## 2. Infrastructure Interceptors

### Message Brokers (Kafka & RabbitMQ)

* **Zero-Payload Strategy:** Interceptors ignore message bodies to avoid OOM crashes on megabyte-scale payloads. Only lightweight metadata (Topic/RoutingKey and Headers) is evaluated.
* **Context-Aware Delays:** Instead of `time.Sleep()`, the engine uses context-aware `select` blocks. Cancelling the supplied context interrupts the delay.

### SQL & NoSQL Drivers

* **SQL execution:** The wrapper checks BEGIN and statement execution. Prepare, Commit and Rollback pass through. Statements inside a transaction can fail. Driver retries can cause new decisions.
* **Redis:** A simulated miss omits a selected GET, HGET or ZSCORE from a read-only batch. Failed mixed batches stop before dispatch.
* **MongoDB:** The Started callback records error decisions without returning an error. Use the explicit RunCommand wrapper for synthetic command errors. Dial failures affect new connections.

---

## 3. Reliability & Integrity

### Amnesia-Proof Watcher

After a file event the watcher waits 300 ms and tries to reattach up to ten times. If a replacement is missing throughout the retry window, verify that the next edit reloads.

### Multi-Phase Validation (The Nihilist Guard)

Remote and local payloads are subjected to strict validation before mutating engine memory:

* **Safety bounds:** Up to 1,024 policies, one hour per delay or RAM interval and 4,096 MiB per RAM chunk.
* **Atomic Rollback:** If any rule in a batch fails validation, the entire update is rejected using `errors.Join`, maintaining the last-known-good state.

### Remote Sensor Hardening
* **Kubernetes watcher:** The JSON decoder reads up to 5 MiB of the API response.
* **Redis acknowledgements:** Publication runs asynchronously with a two-second timeout. Acknowledgements can be lost.

---

## 4. Resource Sabotage Units

The resource monitor checks active rules every two seconds and cancels the previous workers when the aggregate policy hash changes.

* **Page allocation:** The RAM worker touches each system page. Workers share a 4,096 MiB budget.
* **Cleanup:** On cancellation, workers release references and request garbage collection. Resident memory can decline later.

---

## 5. Observability & Tracing

### Standardized Labeling

Instrumented fault counters are reported to Prometheus using a standardized `protocol:target` labeling convention (e.g., `sql:database`, `grpc:/pb.Svc/Method`). This prevents data fragmentation in multi-protocol dashboards.

### Distributed Tracing (OpenTelemetry)

Pastaay uses the OpenTelemetry tracing API.

* **Asynchronous Telemetry:** Utilizes a `BatchSpanProcessor` to flush spans asynchronously via gRPC.
* **Collector outages:** Export can lose spans. Test backpressure under the application’s actual sampling configuration.

---

## 6. The Control Plane (pastaayctl & Operator)

Pastaay includes a senior-grade control plane designed to manage the lifecycle of chaos from offensive strikes to post-mortem analysis:

### pastaayctl (CLI Orchestrator)
* **Imperative Strikes:** Bypasses YAML overhead for rapid testing via direct flags.
* **SLA-guarded automation:** By default, `run` requests a halt after three consecutive failed or slow probes.
* **Strategic Planning:** Includes a policy linter and blast radius forecaster to calculate a **Weighted Risk Score** before execution.

### Pastaay Kubernetes Operator (Cloud-Native Orchestrator)
* **CRD Management:** Introduces the `ChaosPolicy` Custom Resource, allowing SREs to manage chaos rules natively via `kubectl`.
* **Autonomous rollback:** A positive duration schedules a reconciliation relative to first application. Expiry and deletion require HTTP 200 for the remaining set.
* **GitOps Ready:** Fully compatible with ArgoCD and Flux. You can store your chaos policies in Git and let the Operator sync them directly into the Pastaay Engine's memory via authenticated webhooks.
---

### Appendix: OpenTelemetry Span Reference

Pastaay generates specific span names based on the protocol and the type of fault injected. You can search for these exact span names in your tracing UI (Jaeger/Zipkin):

**HTTP & gRPC:**

* `pastaay.http.latency` / `pastaay.http.error`
* `pastaay.grpc.latency` / `pastaay.grpc.error`

**Databases & Caches:**

* `pastaay.sql.latency` / `pastaay.sql.error`
* `pastaay.mongo.latency` / `pastaay.mongo.error`
* `pastaay.redis.latency` / `pastaay.redis.error`
* `pastaay.redis.pipeline_latency` / `pastaay.redis.pipeline_error` *(Pipeline batches)*

**Message Brokers:**

* `pastaay.kafka.latency` / `pastaay.kafka.error`
* `pastaay.kafka.drop` *(Silent message omission)*
* `pastaay.rabbitmq.latency` / `pastaay.rabbitmq.error`
* `pastaay.rabbitmq.drop` *(Silent message omission)*

<br>

<p align="center">
  <img src="assets/common_footer.gif" alt="Pastaay Bottom Banner">
</p>
