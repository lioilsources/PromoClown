#!/usr/bin/env bash
# Deploy the private vault repo to JODA.
#
#   deploy/vault/deploy.sh <vault dir> [joda]
#
# Accounts and grants are edited in the repo. Secrets and grants made by a
# button are born on JODA, so they come back here first and get committed there.
# promo-api picks the change up within a minute and reports it in the chat.
set -euo pipefail

vault=$(cd "${1:?usage: deploy.sh <vault dir> [host]}" && pwd)
host=${2:-joda}
repo=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
dest=deploy/PromoClown/deploy/promo-api/vault

echo "==> secrets (encrypted) and button grants ← $host"
mkdir -p "$vault/grants.d"
if ssh "$host" "test -e $dest/secrets.sops.yaml"; then
    rsync -a "$host:$dest/secrets.sops.yaml" "$vault/"
fi
for f in $(ssh "$host" "cd $dest/grants.d && ls | grep '[.]yaml\$' || true"); do
    # Known to git but gone from the tree = deleted on purpose; do not revive it.
    if [ ! -e "$vault/grants.d/$f" ] && [ -z "$(git -C "$vault" log -1 --format=%h -- "grants.d/$f" 2>/dev/null)" ]; then
        rsync -a "$host:$dest/grants.d/$f" "$vault/grants.d/"
    fi
done

echo "==> check"
(cd "$repo" && go run ./cmd/sasekctl check "$vault")

echo "==> accounts and grants → $host"
rsync -a "$vault/accounts.yaml" "$vault/grants.yaml" "$host:$dest/"
rsync -a --delete --include='*.yaml' --exclude='*' "$vault/grants.d/" "$host:$dest/grants.d/"
git -C "$vault" status --short
