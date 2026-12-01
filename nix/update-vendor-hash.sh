# Recomputes nix/vendor-hash. Run it from inside the repository, after changing
# go.mod or go.sum, with: nix run .#update-vendor-hash

cd "$(git rev-parse --show-toplevel)"

file=nix/vendor-hash
placeholder='sha256-AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA='

printf '%s\n' "$placeholder" >"$file"
# Flakes only see files that git knows about.
git add --intent-to-add "$file" 2>/dev/null || true

# The build fails with the wrong hash and reports the right one.
log=$(nix build .#sql-no-more --no-link 2>&1 || true)
hash=$(printf '%s\n' "$log" | sed -n 's/^ *got: *\(sha256-[A-Za-z0-9+\/]*=*\).*/\1/p' | head -n 1)

if [ -z "$hash" ]; then
  printf '%s\n' "$log" >&2
  echo "update-vendor-hash: no hash in the build output, see above" >&2
  exit 1
fi

printf '%s\n' "$hash" >"$file"
echo "update-vendor-hash: $hash"

nix build .#sql-no-more --no-link
