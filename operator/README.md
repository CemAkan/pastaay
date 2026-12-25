# operator
Reconciles ChaosPolicy resources into a running Pastaay engine. Run these commands from the operator directory.

## Description
Each update posts a complete set of policies from one namespace. See the [operator guide](../docs/operator.md) for configuration and rollback.

## Getting Started

### Prerequisites
- go version v1.25.7+
- Docker for image builds.
- kubectl compatible with your cluster.
- Access to a disposable Kubernetes cluster.

### To Deploy on the cluster
**Build and push your image to the location specified by `IMG`:**

```sh
make docker-build docker-push IMG="${IMG:?Set the operator image}"
```

**NOTE:** This image ought to be published in the personal registry you specified.
And it is required to have access to pull the image from the working environment.
Make sure you have the proper permission to the registry if the above commands don’t work.

**Install the CRDs into the cluster:**

```sh
make install
```

**Deploy the Manager to the cluster with the image specified by `IMG`:**

```sh
make deploy IMG="${IMG:?Set the operator image}"
```

> Review the required RBAC bindings for your cluster.


**Create instances of your solution**
You can apply the samples (examples) from the config/sample:

```sh
kubectl -n "${PASTAAY_ENGINE_NAMESPACE:-default}" apply -k config/samples/
```

> The sample injects SQL errors with no expiry. Use a disposable namespace matching the controller setting.

### To Uninstall
**Delete the instances (CRs) from the cluster:**

```sh
kubectl -n "${PASTAAY_ENGINE_NAMESPACE:-default}" delete -k config/samples/
```

**Delete the APIs(CRDs) from the cluster:**

```sh
make uninstall
```

**UnDeploy the controller from the cluster:**

```sh
make undeploy
```

## Project Distribution

Following the options to release and provide this solution to the users.

### By providing a bundle with all YAML files

1. Build the installer for the image built and published in the registry:

```sh
make build-installer IMG="${IMG:?Set the operator image}"
```

**NOTE:** The makefile target mentioned above generates an 'install.yaml'
file in the dist directory. This file contains all the resources built
with Kustomize, which are necessary to install this project without its
dependencies.

2. Using the installer

Users can just run 'kubectl apply -f <URL for YAML BUNDLE>' to install
the project, i.e.:

```sh
kubectl apply -f dist/install.yaml
```

### By providing a Helm Chart

1. Build the chart using the optional helm plugin

```sh
kubebuilder edit --plugins=helm/v2-alpha
```

2. See that a chart was generated under 'dist/chart', and users
can obtain this solution from there.

**NOTE:** If you change the project, you need to update the Helm Chart
using the same command above to sync the latest changes. Furthermore,
if you create webhooks, you need to use the above command with
the '--force' flag and manually ensure that any custom configuration
previously added to 'dist/chart/values.yaml' or 'dist/chart/manager/manager.yaml'
is manually re-applied afterwards.

## Contributing
Run `make test` and inspect generated changes before submitting a patch.

**NOTE:** Run `make help` for more information on all potential `make` targets

More information can be found via the [Kubebuilder Documentation](https://book.kubebuilder.io/introduction.html)

## License

Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.


### Engine scope

Set `PASTAAY_ENGINE_NAMESPACE` to the namespace whose policies the engine
should receive (default `default`). Unless `PASTAAY_ENGINE_URL` is set, the
service name uses that namespace. Run one controller per engine. Before
changing scope, delete the old policies and wait for rollback to complete.
If the engine is unreachable, the controller retries and keeps the finalizer
until it receives HTTP 200.
