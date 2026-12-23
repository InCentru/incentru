# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0

curl -s -u "$WP_LOGIN" "$SITE/wp-json/wp/v2/users?context=edit&roles=subscriber&orderby=registered_date&order=desc&per_page=100&_fields=id,username,email,registered_date" |
  jq -r '.[] | select(.registered_date > (now - 30*86400 | todate)) | "\(.id) \(.username) \(.email)"'
