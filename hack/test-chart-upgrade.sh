#!/usr/bin/env bash
# Upgrades the last chart without the CRD upgrade job to the given chart. Run it only against a disposable cluster.
set -euo pipefail

if [[ $# -ne 4 ]]; then
  echo "Usage: $0 <kube-context> <chart package> <image repository> <image tag>" >&2
  exit 1
fi
context=$1 chart=$2 repository=$3 tag=$4
root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
crds=$root/config/crd/bases
release=upgrade-test
deployment=deploy/$release-eck-custom-resources-operator

kube() { kubectl --context "$context" --namespace default "$@"; }
helm_() { helm --kube-context "$context" --namespace default "$@"; }

helm_ install "$release" eck-custom-resources-operator --version 0.7.4 \
  --repo https://xco-sk.github.io/eck-custom-resources/ --wait --timeout 3m
helm_ upgrade "$release" "$chart" --atomic --timeout 3m \
  --set image.repository="$repository" --set image.tag="$tag"

echo 'Checking that the cluster has the current CRDs'
kube diff --server-side --force-conflicts --filename "$crds"

echo 'Checking that the upgrade job cleaned up'
leftovers=$(kube get jobs,configmaps,serviceaccounts,clusterroles,clusterrolebindings \
  --selector app.kubernetes.io/name=eck-custom-resources-operator-crds --output name)
if [[ -n "$leftovers" ]]; then
  echo "Left behind: $leftovers" >&2
  exit 1
fi

echo 'Checking that all controllers run'
files=("$crds"/*.yaml)
# ElasticsearchInstance and KibanaInstance have no controller.
expected=$((${#files[@]} - 2))
for _ in {1..45}; do
  logs=$(kube logs "$deployment")
  running=$(grep -c 'Starting workers' <<<"$logs" || true)
  if [[ $running -eq $expected ]]; then
    echo "All $expected controllers run"
    exit 0
  fi
  sleep 2
done
echo "Only $running of $expected controllers run" >&2
echo "$logs" >&2
exit 1
