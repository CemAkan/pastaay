<p align="center">
  <img src="docs/assets/main_header.png" alt="Pastaay Logo">
  <br>
  <img src="docs/assets/main_description.png" alt="Pastaay Description">
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Release-v2.4.0-stable.svg" alt="Release">
  <img src="https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go" alt="Go Version">
  <img src="https://img.shields.io/badge/License-MIT-green.svg" alt="License">
</p>

<p align="center">
  <a href="#quick-start"><img src=".github/readme/quick-start.svg" alt="Quick start" height="40"></a>
  <a href="#documentation"><img src=".github/readme/guides.svg" alt="Documentation" height="40"></a>
  <a href="docs/releases/v2.4.0.md"><img src=".github/readme/release.svg" alt="Release notes" height="40"></a>
</p>

## Core Architecture & Features

**The Chaos Engine**
* **Universal Interceptors:** Native fault injection for Kafka, RabbitMQ, HTTP, gRPC, SQL, MongoDB, and Redis.
* **Resource Sabotage:** Simulate CPU and memory pressure with cancellable workers.
* **Webhook protection:** Token verification and a 1 MiB read limit on policy updates.
* **gRPC streams:** Pin a decision per policy or sample on each message.

**Control & Observability**
* **AI SRE Copilot (Oracle):** Review generated YAML before applying it through the CLI or console.
* **Kinetic Control Plane:** Fleet wide orchestration via the **`pastaayctl`** CLI, featuring imperative strikes, SLA guarded autopilot, and real time telemetry dashboards.
* **Distributed Tracing:** OpenTelemetry spans on injected faults, with optional OTLP export.
* **Self aware Sensors:** Real time health monitoring and asynchronous telemetry for remote control providers.
* **Web Console:** Centralized dashboard with real time telemetry grid, drag and drop policy builder, and the **Resilience Probe**, an Apdex based system resilience monitor with server side proxy probing and diagnostic field popovers.

**Cloud native & GitOps**
* **Kubernetes Native:** Seamlessly manage chaos via Custom Resource Definitions (`ChaosPolicy`) powered by the Pastaay Operator.
* **GitOps Ready:** Manage policies through Argo CD. The operator reconciles the remaining set on expiry.
* **CI/CD Integration:** Native GitHub Action (`pastaay-strike`) to execute SLA guarded chaos experiments directly in your pipelines.
---

## Hot reloading & Reactivity

The manager indexes policies by protocol. A lookup returns a shared read-only slice. Matching costs grow with the number of candidate rules.

<p align="center">
  <img src="docs/assets/hot_reload_demo.gif" width="850" alt="Pastaay Hot reloading Demonstration">
</p>

---

## Distributed Tracing (OpenTelemetry)

Pastaay attaches spans to the request context when injecting faults. Export and sampling depend on the configured provider.

The integration demo reads the following settings. In your own service, pass the collector endpoint to `tracing.InitProvider`.

| Environment Variable | Description | Example |
| :--- | :--- | :--- |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | The gRPC endpoint of your OTel Collector. If left empty, tracing safely defaults to the default no-op provider. | `http://otel-collector:4317` |
| `PASTAAY_WEBHOOK_TOKEN` | Shared secret for webhook API and web console. When set, all `/console/api/*` and `/chaos/webhook` routes require `X-Pastaay-Token` header. | `my-secret-token` |
| `PASTAAY_DEV_ALLOW_NO_TOKEN` | Set to `1` to allow access when no token is configured. Only for local development. Never set in production. | `1` |

### Export costs
Export runs asynchronously. Creating spans, updating metrics and recording events still take time and can allocate memory.

---

## Policy lookup

The manager indexes policies by protocol. Each wrapper checks the relevant rules. The broker benchmark below shows one measured path. Other workloads can allocate memory and incur additional matching costs.

<p align="center">
  <img src="docs/assets/benchmark.png" alt="Broker evaluator benchmark">
</p>

---

## Evolution & Roadmap

<p align="center">
  <img src="docs/assets/milkshake4drBishop.gif" alt="FRINGE <3">
</p>

Pastaay is a continuously evolving enterprise chaos engineering suite. Our development phases are strictly focused on cloud native scalability and GitOps integrations.

| Phase              | Theme | Architecture Goals |
|:-------------------| :--- | :--- |
| **Current (v2.4.0)** | **Driver and operator updates** | Redis key selection, pipeline handling, gRPC stream decisions and namespace-scoped rollback. |
| **Next**           | **CEL driven Rule Engine** | **Dynamic Evaluation:** Integrating Google's Common Expression Language (CEL) to allow complex, AST-compiled conditional chaos rules (e.g., payload limits, header regex) in a future version. |
| **Future**         | **Trace aware Injection** | **context propagated Chaos:** Leveraging OpenTelemetry Baggage to inject faults based on the complete distributed request journey, targeting specific end-to-end transaction flows across the fleet. |

## Web Console

The integration demo serves the **Web Console** at `http://localhost:2112/console`. Go embeds the templates, guides and static files. Some browser libraries load from CDNs.

<p align="center">
  <img src="docs/assets/web_console_demo.gif" width="850" alt="Pastaay Web Console Demo">
</p>

**Telemetry Panels**, A modular, drag and drop grid with persistent layout:

* **Global Fault Velocity:** Real time line chart of total fault injection rate (events/s). Powered by ECharts, reading `pastaay_injected_faults_total` directly from the engine's Prometheus gatherer.
* **Blast Radius Matrix:** Stacked bar chart correlating errors, latency spikes, and dropped connections across the top 5 most targeted services.
* **System Output Journal:** Filter events by pod and protocol, inspect trace IDs and view Kubernetes pod logs when configured.
* **Resilience Probe:** Apdex based health monitor probing target URLs through a **server side proxy** (`POST /console/api/probe`) to bypass CORS. Features multi target round robin, EMA smoothed scoring, adjustable thresholds, and clickable diagnostic popovers.

**Key Capabilities:**
* **Sortable & Persistent:** Drag and drop reordering saved to `localStorage`.
* **Expand/Collapse:** Each panel expands to show detailed diagnostics and tuning controls.
* **Engine Status Bar:** Live sensor fabric, active policy count, and emergency `HALT EXPERIMENTS`.
* **Dark/Light Theme:** Toggle persisted across sessions.

**Additional Views:**

* **Builder**: Preview YAML and estimate risk before deployment. Editing preserves loaded header filters, warm-up and command exclusions.
* **Oracle**: Review policy suggestions generated from the prompt and supplied context.
* **Docs**: Browse the embedded guides and diagrams from the sidebar.

<p align="center">
  <a href="docs/web_console.md"><img src=".github/readme/web-console.svg" alt="Web console" height="40"></a>
</p>

---

## Documentation

<p align="center">
  <a href="docs/configuration.md"><img src=".github/readme/configuration.svg" alt="Configuration" height="40"></a>
  <a href="docs/architecture.md"><img src=".github/readme/architecture.svg" alt="Architecture" height="40"></a>
  <a href="docs/remote_control.md"><img src=".github/readme/remote.svg" alt="Remote control" height="40"></a>
  <a href="docs/pastaayctl.md"><img src=".github/readme/cli.svg" alt="pastaayctl" height="40"></a>
</p>
<p align="center">
  <a href="docs/operator.md"><img src=".github/readme/operator.svg" alt="Operator" height="40"></a>
  <a href="examples/gitops/README.md"><img src=".github/readme/gitops.svg" alt="GitOps" height="40"></a>
  <a href="docs/web_console.md"><img src=".github/readme/web-console.svg" alt="Web console" height="40"></a>
  <a href="docs/releases/v2.4.0.md"><img src=".github/readme/release.svg" alt="Release notes" height="40"></a>
</p>

---

##  Installation

```bash
go get github.com/CemAkan/pastaay/pkg/ritual@65ba7672a3ed
```

---

## Quick Start

### 1. Create a Configuration File (`pastaay.yaml`):

```yaml
version: 1
warmup_duration: "10s"
enable_default_ignored: true

policies:
   - name: "custom-http-failure"
     target: "/api/hello"
     type: "http"
     error_chance: 1.0
     error_code: 429
     error_body: '{"error": "Pastaay Chaos: Rate Limit Exceeded"}'

   - name: "mongo-kill-switch"
     target: "all"
     type: "mongo"
     drop_connection: true
```

### 2. Integrate into your Go application:

```go
package main

import (
    "context"
    "log"
    "net/http"
    "github.com/CemAkan/pastaay/pkg/config"
    "github.com/CemAkan/pastaay/pkg/ritual"
    "github.com/CemAkan/pastaay/pkg/metrics"
)

func main() {
   // Load the configuration and watch for changes.
   cfg, err := config.LoadConfig("pastaay.yaml")
   if err != nil { log.Fatal(err) }
   cfgManager := config.NewManager(cfg)
   stop, err := config.WatchConfig("pastaay.yaml", cfgManager.Update)
   if err != nil { log.Fatal(err) }
   defer stop()

   // Start Prometheus metrics server
   metrics.StartServer(context.Background(), "127.0.0.1:2112")

   // Setup your standard router
   mux := http.NewServeMux()
   mux.HandleFunc("/api/hello", func(w http.ResponseWriter, r *http.Request) {
      w.Write([]byte("Hello, World!"))
   })

   // Wrap with Pastaay Chaos Middleware
   chaosHandler := ritual.Middleware(cfgManager)(mux)
   log.Print(http.ListenAndServe("127.0.0.1:8080", chaosHandler))
}
```

Run `go run .` beside `pastaay.yaml`. After the ten-second warm-up, `curl -i http://127.0.0.1:8080/api/hello` returns 429. The MongoDB rule requires a separately instrumented MongoDB client.

### 3. Deploy the Operator (Optional, for Kubernetes environments):

```bash
# Register the CRD
make -C operator install

# Deploy the operator to your cluster
make -C operator deploy IMG="${IMG:?Set IMG to a published operator image}"
```

---

## Running the Demos

Pastaay ships with two distinct examples to help you understand both its integration mechanics and its real time reactivity.
1. The Integration Demo
   A local integration stack for the URL shortener, databases and brokers. Use an isolated environment because the demo enables anonymous development access.

```bash
go mod vendor
cd examples/demo
docker compose up -d --build
docker compose logs -f app
```

* **API:** `http://localhost:8080`
* **Metrics:** `http://localhost:2112/metrics`
* **Web Console:** `http://localhost:2112/console`
* **Jaeger:** `http://localhost:16686`

<br>

2. The TUI Visualizer (Vortex)
   The terminal visualizer demonstrates hot reloading in the GIF above.

```bash
cd examples/visualizer
   # Note: Use 'run' instead of 'up' to ensure a clean TTY for the visualizer
   docker compose run --rm --service-ports app
```
<br>

---

## Contributing

Contributions from the community are always welcome❤️ Whether you are looking to build a new protocol interceptor, patch a core bug, or refine the documentation, your input is highly valued.

<p align="center">
  <a href="CONTRIBUTING.md"><img src=".github/readme/contributing.svg" alt="Contributing" height="40"></a>
</p>

---

##  License

<p align="center">
  <a href="LICENSE"><img src=".github/readme/license.svg" alt="MIT License" height="40"></a>
</p>

---

## Read the Deep Dive

<p align="center">
  <a href="https://medium.com/@cemakan/i-built-a-chaos-engineering-engine-that-goes-where-no-tool-has-gone-before-65d88fb141f3"><img src=".github/readme/article.svg" alt="Read on Medium" height="40"></a>
</p>

16 sections covering every interceptor, the watcher, the guard, the Oracle prompt engineering, and the production bugs I hit along the way.

---

<br>

<p align="center">
  <img src="docs/assets/main_footer.png" alt="Pastaay QR Code">
</p>
