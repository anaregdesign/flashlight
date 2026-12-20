# Flashlight Helm distribution

[Install Flashlight with Hitch](flashlight-hitch/README.md) · [Default values](flashlight-hitch/values.yaml)

Run `deploy/helm/check.py` with Helm 4, Python 3 and PyYAML to lint, package and check rendered resources. Run `deploy/helm/kind-smoke.sh` to install in Direct mode, switch to two Gateways, write through Gateway, replace both Gateways and reattach retained volumes in Direct mode. The test verifies the same document revisions after each transition. CI runs the live test for chart changes and chart release tags.

## Publish a version

1. Review the Store, Gateway and Server releases. Pin their multi-platform digests, update the chart guide and set the Server `appVersion`. Bump the chart's own SemVer `version` for every new package, including template-only changes.
2. After merge and CI, create a new Git tag matching `chart/vX.Y.Z` on the tested commit. For example, `chart/v0.3.0` publishes chart version `0.3.0`. Go module tags and merges do not publish charts.
3. The [release workflow](../../.github/workflows/release-helm.yml) runs CI, checks the version, refuses an existing tag in the registry, pushes to GHCR with the repository token and compares a fresh download with the uploaded archive.
4. On first publication, verify the package is linked to `anaregdesign/flashlight` and [set its visibility to public](https://docs.github.com/en/packages/learn-github-packages/configuring-a-packages-access-control-and-visibility). Verify anonymous access with a clean Helm and Docker configuration using `helm pull oci://ghcr.io/anaregdesign/charts/flashlight-hitch --version 0.3.0` for the published release.
5. Register `oci://ghcr.io/anaregdesign/charts/flashlight-hitch` once as a Helm repository on [Artifact Hub](https://artifacthub.io/docs/topics/repositories/helm-charts/). Confirm that it indexes the published version. Use the installation guide as the destination for the GitHub Pages link.
