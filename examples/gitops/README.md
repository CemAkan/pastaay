<p align="center">
  <img src="../../docs/assets/gitops_header.png" alt="Gitops Header">
</p>

<br>

This directory contains reference architectures for deploying and managing Pastaay Chaos Policies via GitOps.

## Why GitOps for Chaos Engineering?
In enterprise environments, executing chaos strikes manually via CLI is risky and un-auditable. By adopting GitOps:
1. **Auditability:** Every chaos experiment is a Git commit. You know exactly *who* triggered it, *when*, and *why* (via Pull Request reviews).
2. **Autonomous rollback:** At expiry the operator posts the remaining set and marks the object Expired after acknowledgement.
3. **Disaster Recovery:** If a cluster goes down, your chaos scenarios remain safely version-controlled in Git.

## Quick Start (ArgoCD)
1. Fork or create a repository for your Kubernetes manifests.
2. Place your `ChaosPolicy` YAML files in a designated path (e.g., `chaos-engineering/production`).
3. Replace the placeholder repository and path in `argocd-application.yaml`. Set `PASTAAY_ENGINE_NAMESPACE=pastaay-system` for the supplied manifests. Review pruning and self-healing before applying the Application. Verify the engine after sync and wait for the finalizer on deletion.

<br>

<p align="center">
  <img src="../../docs/assets/common_footer.gif" alt="Pastaay Bottom Banner">
</p>
