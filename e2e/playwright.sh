#!/bin/sh
# Entrypoint of the playwright container: trust the e2e CA, then run the tests.
set -eu
# Chromium on Linux trusts CAs from this NSS database. Playwright's
# ignoreHTTPSErrors is not enough: service worker registration still fails.
mkdir -p "$HOME/.pki/nssdb"
certutil -N -d "sql:$HOME/.pki/nssdb" --empty-password
certutil -A -d "sql:$HOME/.pki/nssdb" -t C,, -n guacscale-e2e -i /certs/ca.pem
npm ci --no-audit --no-fund
exec npx playwright test "$@"
