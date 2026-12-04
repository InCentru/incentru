# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0
#
# A throwaway Active Directory domain controller (Samba) for the connector's integration tests.
# It is built from Debian's samba packages because there is no maintained upstream image; the base
# image is pinned by digest and the packages are upgraded on every build.
FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0

RUN apt-get update \
 && apt-get -y upgrade \
 && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
      samba samba-ad-dc samba-ad-provision samba-dsdb-modules winbind ldb-tools \
 && rm -rf /var/lib/apt/lists/*

COPY entrypoint.sh schema-attributes.ldif schema-user.ldif /
EXPOSE 389 636
ENTRYPOINT ["/bin/sh", "/entrypoint.sh"]
