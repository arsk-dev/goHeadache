#!/bin/sh
# Releases an update to the CardputerZero AppStore.
#
#   packaging/release.sh patch     1.2.3 -> 1.2.4
#   packaging/release.sh minor     1.2.3 -> 1.3.0
#   packaging/release.sh major     1.2.3 -> 2.0.0
#   packaging/release.sh publish   publish the version that is already built
#
# The first three commit the new version, build the package and stop, so it can
# be tried on a device. Nothing leaves this computer until the version is typed
# to confirm; after that the store merges the update by itself once its checks
# pass.
#
# Needs go, git, jq, python3, dpkg (macOS: brew install dpkg jq) and gh, logged
# in to the account that owns the app.
set -eu
cd "$(dirname "$0")/.."

store=CardputerZero/packages
bucket=czdev-buffer

die() {
	echo "release: $*" >&2
	exit 1
}

usage() {
	echo "usage: packaging/release.sh patch|minor|major|publish" >&2
	exit 2
}

[ $# -eq 1 ] || usage
case $1 in patch | minor | major | publish) ;; *) usage ;; esac

for tool in go git jq python3 dpkg dpkg-deb gh; do
	command -v "$tool" >/dev/null || die "$tool is not installed"
done

pkg=$(jq -r .package_name app-builder.json)
version=$(jq -r .version app-builder.json)
program=$(jq -r .bin_name app-builder.json)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# --- checks that apply to every command ---

[ "$(git branch --show-current)" = main ] || die "not on main"
[ -z "$(git status --porcelain)" ] || die "there are uncommitted changes; commit them first"
git fetch -q origin main
git merge-base --is-ancestor origin/main HEAD || die "origin/main has commits that are not here; pull first"

login=$(gh api user -q .login) || die "gh is not logged in"
fork=$login/packages

files=$(gh api "repos/$store/contents/pool/main/$pkg" -q '.[].name' 2>/dev/null) ||
	die "$pkg is not in the store yet, or GitHub can't be reached"
published=0
for file in $files; do
	case $file in
	*.deb.release.json)
		v=${file#"${pkg}"_}
		v=${v%_*}
		if dpkg --compare-versions "$v" gt "$published"; then published=$v; fi
		;;
	esac
done

open=$(gh pr list -R "$store" --author "$login" --limit 100 --json url,headRefName \
	-q ".[] | select(.headRefName | startswith(\"publish/$pkg-\")) | .url")
[ -z "$open" ] || die "an update is already waiting: $open"

# --- bump, commit and build ---

if [ "$1" != publish ]; then
	echo "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$' || die "version $version is not X.Y.Z"
	major=${version%%.*}
	patch=${version##*.}
	minor=${version#*.}
	minor=${minor%.*}
	case $1 in
	patch) new=$major.$minor.$((patch + 1)) ;;
	minor) new=$major.$((minor + 1)).0 ;;
	major) new=$((major + 1)).0.0 ;;
	esac
	dpkg --compare-versions "$version" le "$published" ||
		die "$version is not in the store yet; run '$0 publish' instead of bumping again"
	go vet ./...

	echo "$version -> $new"
	sed "s/^\( *\"version\": *\)\"$version\"/\1\"$new\"/" app-builder.json >"$tmp/app.json"
	[ "$(jq -r .version "$tmp/app.json")" = "$new" ] || die "could not change the version in app-builder.json"
	cat "$tmp/app.json" >app-builder.json
	git commit -q -m "release $new" app-builder.json
	version=$new
	packaging/build-deb.sh
fi

# --- check the package ---

deb=dist/${pkg}_${version}_arm64.deb
name=${deb#dist/}
tag=v$version
dpkg --compare-versions "$version" gt "$published" || die "$version is not newer than $published in the store; bump it first"
[ -f "$deb" ] || die "$deb is missing; run packaging/build-deb.sh"
[ "$(dpkg-deb -f "$deb" Version)" = "$version" ] || die "$deb is not version $version"
dpkg-deb --fsys-tarfile "$deb" | tar -xOf - "./usr/bin/$program" >"$tmp/bin"
go version -m "$tmp/bin" >"$tmp/buildinfo"
grep -q "vcs.revision=$(git rev-parse HEAD)" "$tmp/buildinfo" && grep -q 'vcs.modified=false' "$tmp/buildinfo" ||
	die "$deb was not built from the current commit; run packaging/build-deb.sh and try it again"
if git rev-parse -q --verify "refs/tags/$tag" >/dev/null; then
	[ "$(git rev-parse "$tag^{commit}")" = "$(git rev-parse HEAD)" ] || die "tag $tag is on another commit"
fi

# --- prepare the store change and run the store's own checks on it ---

git clone -q --depth=1 --filter=blob:none --no-checkout "https://github.com/$store.git" "$tmp/store"
git -C "$tmp/store" sparse-checkout set --no-cone '/pool/main/*/meta.json' "/pool/main/$pkg/" '/.github/scripts/'
git -C "$tmp/store" checkout -q
base=$(git -C "$tmp/store" rev-parse HEAD)
dir=$tmp/store/pool/main/$pkg
sha=$(shasum -a 256 "$deb" | cut -d' ' -f1)
url=https://github.com/$fork/releases/download/$bucket/$name

# The published listing is the base, so what the store added to it survives.
jq -n --slurpfile old "$dir/meta.json" --slurpfile app app-builder.json \
	--arg login "$login" --arg now "$(date -u +%Y-%m-%dT%H:%M:%S+00:00)" '
	def base: sub(".*/"; "");
	$old[0] as $old | $app[0] as $app | $app.store as $s
	| $old
	+ ({title: $app.app_name, icon: ($s.icon | base), screenshots: [$s.screenshots[] | "screenshots/" + base]}
		+ ($s | {summary, description, categories, locales, license, source_repo, permissions, share_code})
		| with_entries(select(.value != null)))
	+ {author: (($old.author // {}) + ($s.author // {}) + {github: $login}), updated_at: $now}
	' >"$tmp/meta.json"
rm -rf "$dir/screenshots" "$dir"/*.deb.release.json
mkdir "$dir/screenshots"
jq -r '.store.screenshots[]' app-builder.json | while IFS= read -r shot; do
	cp "$shot" "$dir/screenshots/"
done
cp "$(jq -r .store.icon app-builder.json)" "$dir/"
cp "$tmp/meta.json" "$dir/meta.json"
jq -n --arg filename "$name" --arg url "$url" --arg sha256 "$sha" --argjson size "$(($(wc -c <"$deb")))" \
	--arg package "$pkg" --arg version "$version" --arg login "$login" '
	{$filename, $url, $sha256, $size, $package, $version, architecture: "arm64",
	 uploaded_by: $login, uploader_email: ($login + "@users.noreply.github.com")}
	' >"$dir/$name.release.json"

scripts=$tmp/store/.github/scripts
DEB_MAINTAINER=$(dpkg-deb -f "$deb" Maintainer) \
	python3 -I "$scripts/store_meta_policy.py" "$pkg" "$dir" "$tmp/store/pool/main" "$tmp/errors"
python3 -I "$scripts/install_path_policy.py" "$pkg" "$deb" "$tmp/paths"
for problems in "$tmp/errors" "$tmp/paths"; do
	if [ -s "$problems" ]; then
		cat "$problems" >&2
		die "the store would reject this; nothing was published"
	fi
done

# --- confirm ---

cat <<READY

$pkg $version is ready (the store has $published).

Try it on the device first:
  scp $deb USER@DEVICE:/tmp/
  ssh -t USER@DEVICE sudo dpkg -i /tmp/$name

Publishing pushes main and $tag, uploads the package to $fork
and opens a public pull request that the store merges by itself.

READY
printf 'Type %s to publish, or press Enter to stop: ' "$version"
answer=
read -r answer || echo
if [ "$answer" != "$version" ]; then
	echo "Not published. To continue later: packaging/release.sh publish"
	exit 0
fi

# --- publish ---

git rev-parse -q --verify "refs/tags/$tag" >/dev/null || git tag -a "$tag" -m "$tag"
git push -q --atomic origin main "$tag"
echo "pushed main and $tag"

gh release upload "$bucket" "$deb" -R "$fork" --clobber
curl -sfL --retry 5 --retry-all-errors -o "$tmp/check.deb" "$url" || die "can't download $url; run '$0 publish' to try again"
[ "$(shasum -a 256 "$tmp/check.deb" | cut -d' ' -f1)" = "$sha" ] ||
	die "$url is not the package that was uploaded; run '$0 publish' to try again"
echo "uploaded $name"

# The branch is made on the store's commit first: the fork has that commit even
# when its own main is behind, and a shallow clone could not push it.
branch=publish/$pkg-$version-$(date +%s)
gh api "repos/$fork/git/refs" -f ref="refs/heads/$branch" -f sha="$base" >/dev/null
git -C "$tmp/store" add -A "pool/main/$pkg"
git -C "$tmp/store" commit -q -m "publish: $pkg $version (arm64)"
git -C "$tmp/store" push -q "git@github.com:$fork.git" "HEAD:refs/heads/$branch"

cat >"$tmp/body.md" <<BODY
## Package: \`$pkg\`

| Field | Value |
|-------|-------|
| Version | $version (was $published) |
| Architecture | arm64 |
| SHA-256 | \`$sha\` |
| Binary | [$name]($url) |
| Source | $(jq -r .store.source_repo app-builder.json) (tag \`$tag\`) |
BODY
gh pr create -R "$store" --base main --head "$login:$branch" \
	--title "publish: $pkg $version" --body-file "$tmp/body.md"
echo "Keep $name in $fork until $version is in the store."
