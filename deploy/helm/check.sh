#!/usr/bin/env bash
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0
#
# Checks the Helm chart: lints and renders it with each value set in deploy/helm/ci, validates the
# rendered manifests against the Kubernetes schemas with kubeconform, and checks that the chart
# refuses incomplete values. Needs helm and kubeconform on the PATH.
set -euo pipefail

cd "$(dirname "$0")"
chart=incentru
kubernetes_version="${KUBERNETES_VERSION:-1.34.12}"

fail() {
	echo "FAIL: $*" >&2
	exit 1
}

schemas="$(mktemp -d)"
trap 'rm -rf "$schemas"' EXIT

# validate checks manifests against the schemas, and tries again when one could not be downloaded.
validate() {
	local wait out
	for wait in 2 5 10 0; do
		if out="$(kubeconform -strict -summary -cache "$schemas" -kubernetes-version "$kubernetes_version" <<<"$1" 2>&1)"; then
			echo "$out"
			return 0
		fi
		grep -q 'failed downloading schema' <<<"$out" || break
		sleep "$wait"
	done
	echo "$out"
	return 1
}

count_policies() {
	grep -c '^kind: NetworkPolicy$' <<<"$1" || true
}

for values in ci/*.yaml; do
	echo "== $values"
	helm lint --strict "$chart" -f "$values" >/dev/null || fail "helm lint with $values"
	rendered="$(helm template check "$chart" -f "$values")" || fail "helm template with $values"
	validate "$rendered" || fail "kubeconform with $values"
	policies="$(count_policies "$rendered")"
	case "$values" in
	ci/networkpolicy*.yaml) want=1 ;;
	*) want=0 ;;
	esac
	[ "$policies" = "$want" ] || fail "$values renders $policies NetworkPolicy, want $want"
done

echo "== incomplete values"
if out="$(helm template check "$chart" --set setupKey=x --set networkPolicy.enabled=true 2>&1)"; then
	fail "a NetworkPolicy without networkPolicy.cloud.cidrs renders"
fi
grep -q 'networkPolicy.cloud.cidrs' <<<"$out" || fail "the missing cidrs error does not name networkPolicy.cloud.cidrs: $out"
if out="$(helm template check "$chart" --set setupKey=x --set networkPolicy.enabled=true \
	--set 'networkPolicy.cloud.cidrs={192.0.2.10/32}' --set 'networkPolicy.allow[0].ports={5432}' 2>&1)"; then
	fail "an allow entry without cidrs renders"
fi
grep -q 'networkPolicy.allow\[0\]' <<<"$out" || fail "the missing allow cidrs error does not name the entry: $out"
if helm template check "$chart" >/dev/null 2>&1; then
	fail "the chart renders without setupKey or existingSecret"
fi

echo "chart checks passed"
