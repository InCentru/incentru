# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0

get() { curl -s -u "$1" "$SITE/wp-json/$2"; }
week() {
  echo "$1 to $2"
  get "$SHOP_LOGIN" "wc/v3/reports/sales?date_min=$1&date_max=$2" | jq -r '.[0] | "sales \(.total_sales) net \(.net_sales) orders \(.total_orders) refunds \(.total_refunds)"'
  for kind in posts comments; do
    echo "$kind $(get "$WP_LOGIN" "wp/v2/$kind?after=$1T00:00:00&before=$2T23:59:59&per_page=100&_fields=id" | jq length)"
  done
}
week {from} {to}
week {before_from} {before_to}
get "$SHOP_LOGIN" "wc/v3/reports/top_sellers?date_min={from}&date_max={to}" | jq -r '.[] | "\(.quantity) \(.name)"'
curl -s -o /dev/null -w 'website %{http_code}\n' "$SITE"
