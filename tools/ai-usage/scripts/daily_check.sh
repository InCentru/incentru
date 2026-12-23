# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0

cat > check.sh <<'END'
#!/bin/bash
cd "$(dirname "$0")"
curl -sv -o /dev/null "$SITE" 2>&1 | grep -E 'expire date|< HTTP' || echo "website down"
echo "paid, not shipped: $(curl -s -u "$SHOP_LOGIN" "$SITE/wp-json/wc/v3/orders?status=processing&per_page=100&_fields=id" | jq length)"
curl -s -u "$WP_LOGIN" "$SITE/wp-json/wp/v2/users?context=edit&roles=administrator&per_page=100&_fields=username" | jq -r '.[].username' | sort > admins.new
[ -f admins ] && comm -13 admins admins.new | sed 's/^/new administrator: /'
mv admins.new admins
END
chmod +x check.sh && ./check.sh
