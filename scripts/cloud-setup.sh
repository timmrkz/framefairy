#!/bin/bash
# Setup script for the framefairy cloud environment at claude.ai/code. The
# environment's own setup script only runs this file from the checkout, see
# docs/WORKFLOW.md, so a change here is all a change to the setup takes. It
# runs as root on Ubuntu 24.04 before a session starts, and its result is
# cached.
#
# It installs, side by side:
# - Go 1.27, downloaded from the Go module proxy, so no Go needs to be there
# - Node, of the major docker/ci/Dockerfile pins, which CI builds and tests
#   the interface with, ahead of the Node the machine came with on the
#   search path
# - ffmpeg with libass and libx264, for the tests that render
# - GTK 4 and WebKitGTK 6, for compiling the app
# - the build tools for the ffmpeg we ship. That ffmpeg and the episode's
#   decoder on it are not built here: building ffmpeg from source takes
#   longer than the five minutes a setup script may take and still be
#   cached. Each session builds them in the background instead, see
#   scripts/cloud-decoder.sh
# - the engineering skills from the two plugins Tim added on claude.ai, which
#   do not reach cloud sessions by themselves, as skills Claude loads
#
# A failed step never stops the session. Its log stays in /tmp, and running
# this script again inside a session finishes the job.

GO_VERSION=1.27.1
# The SHA-256 of the toolchain's zip from Go's module proxy, taken from one
# that go mod download had checked against Go's public checksum database.
# Raising GO_VERSION means raising this beside it, the same way:
#   go mod download -json golang.org/toolchain@v0.0.1-goVERSION.linux-amd64
# and sha256sum of the Zip it names.
GO_SHA256=b477e877a104211f3010911c61b501c0c015533d80290ddfa9f3dd43c5b4120e

NODE_VERSION=26.15.1
# The SHA-256 of node-v$NODE_VERSION-linux-x64.tar.xz, from the
# SHASUMS256.txt beside it on nodejs.org. Of the major the CI image's
# FROM node: line names, and internal/workflows fails when the majors
# part. A newer release of that major in the image needs nothing here.
NODE_SHA256=382e7f8a496c242fcfa2063d23d7904cb5b0629a6cb059e26548f047511e41ae

# Each line is a repository on GitHub and the commit its skills are taken
# from. A skill is instructions Claude follows with push rights to this
# repository, so a new version comes in by changing the commit here, where it
# can be read first, and never by itself.
SKILL_SOURCES=(
	"samber/cc-skills-golang 19a0626ae8565d27a7b7bdf59d8d99d94d7e284c"
	"addyosmani/agent-skills 2686b620fc1fed2e8f60c704839c766b8594c6b6"
)

log() { echo "[framefairy setup] $*"; }

install_go() {
	if /usr/local/go/bin/go version 2>/dev/null | grep -q "go$GO_VERSION "; then
		echo "Go $GO_VERSION is already there"
		return 0
	fi
	local name="v0.0.1-go$GO_VERSION.linux-amd64"
	local tmp
	tmp=$(mktemp -d)
	curl -fsSL --retry 3 -o "$tmp/go.zip" \
		"https://proxy.golang.org/golang.org/toolchain/@v/$name.zip" || return 1
	# Nothing is unpacked that is not the zip pinned above.
	local got
	got=$(sha256sum "$tmp/go.zip" | cut -d' ' -f1)
	if [ "$got" != "$GO_SHA256" ]; then
		log "the Go toolchain is not the one pinned: sha256 $got, expected $GO_SHA256"
		rm -rf "$tmp"
		return 1
	fi
	python3 -c 'import sys, zipfile; zipfile.ZipFile(sys.argv[1]).extractall(sys.argv[2])' \
		"$tmp/go.zip" "$tmp" || return 1
	local src="$tmp/golang.org/toolchain@$name"
	chmod +x "$src"/bin/* "$src"/pkg/tool/*/* || return 1
	rm -rf /usr/local/go
	mv "$src" /usr/local/go || return 1
	ln -sf /usr/local/go/bin/go /usr/local/bin/go
	ln -sf /usr/local/go/bin/gofmt /usr/local/bin/gofmt
	rm -rf "$tmp"
	/usr/local/go/bin/go version
}

# Node goes into /usr/local/node, and node, npm and npx into ~/.local/bin,
# which the search path holds before /opt/node22/bin, where the machine
# keeps the Node it came with.
install_node() {
	if /usr/local/node/bin/node --version 2>/dev/null | grep -qx "v$NODE_VERSION"; then
		echo "Node $NODE_VERSION is already there"
	else
		local tmp name="node-v$NODE_VERSION-linux-x64"
		tmp=$(mktemp -d)
		curl -fsSL --retry 3 -o "$tmp/node.tar.xz" \
			"https://nodejs.org/dist/v$NODE_VERSION/$name.tar.xz" || return 1
		local got
		got=$(sha256sum "$tmp/node.tar.xz" | cut -d' ' -f1)
		if [ "$got" != "$NODE_SHA256" ]; then
			log "Node is not the one pinned: sha256 $got, expected $NODE_SHA256"
			rm -rf "$tmp"
			return 1
		fi
		tar -xJf "$tmp/node.tar.xz" -C "$tmp" || return 1
		rm -rf /usr/local/node
		mv "$tmp/$name" /usr/local/node || return 1
		rm -rf "$tmp"
	fi
	local bin="${HOME:-/root}/.local/bin"
	mkdir -p "$bin" || return 1
	for p in node npm npx; do
		ln -sf "/usr/local/node/bin/$p" "$bin/$p" || return 1
	done
	/usr/local/node/bin/node --version
}

install_packages() {
	export DEBIAN_FRONTEND=noninteractive
	local apt=(apt-get -o DPkg::Lock::Timeout=180 -o Acquire::Retries=3 -q)
	# Extra package sources that come with the machine can be outside the
	# allowed network. apt then reports an error, while Ubuntu's own lists
	# still update, so only the install decides.
	"${apt[@]}" update || echo "Some package sources could not be reached, continuing"
	# meson, ninja and nasm build the ffmpeg we ship, see build-ffmpeg.sh.
	"${apt[@]}" install -y --no-install-recommends \
		ffmpeg patchelf pkg-config libgtk-4-dev libwebkitgtk-6.0-dev \
		meson ninja-build nasm || return 1
}

# Every skill goes straight into ~/.claude/skills, the one level Claude Code
# looks in. Some skills link to a folder of shared notes at the root of their
# repository, as ../../references, so that folder goes to ~/.claude/references,
# where the same link finds it. What this script put there is kept in a list,
# so a skill that a newer commit no longer has is removed rather than left
# behind, and skills from anywhere else are never touched.
install_skills() {
	local base="${HOME:-/root}/.claude"
	local list="$base/skills/.framefairy-skills"
	mkdir -p "$base/skills" || return 1
	local tmp
	tmp=$(mktemp -d)
	local entry repo commit
	for entry in "${SKILL_SOURCES[@]}"; do
		read -r repo commit <<<"$entry"
		local src="$tmp/${repo//\//-}"
		git init -q "$src" &&
			git -C "$src" fetch -q --depth 1 "https://github.com/$repo.git" "$commit" &&
			git -C "$src" checkout -q FETCH_HEAD || return 1
		echo "$repo at $commit: $(find "$src/skills" -mindepth 2 -maxdepth 2 -name SKILL.md | wc -l) skills"
	done
	if [ -f "$list" ]; then
		local path
		while read -r path; do
			[ -n "$path" ] && rm -rf "${base:?}/$path"
		done <"$list"
	fi
	: >"$list"
	local skill name
	for skill in "$tmp"/*/skills/*/; do
		[ -f "$skill/SKILL.md" ] || continue
		name=$(basename "$skill")
		cp -r "$skill" "$base/skills/$name" || return 1
		echo "skills/$name" >>"$list"
	done
	local notes copied=0
	for notes in "$tmp"/*/references/; do
		[ -d "$notes" ] || continue
		mkdir -p "$base/references" && cp -r "$notes". "$base/references/" || return 1
		copied=1
	done
	if [ "$copied" = 1 ]; then
		echo "references" >>"$list"
	fi
	rm -rf "$tmp"
}

install_go >/tmp/framefairy-setup-go.log 2>&1 &
go_job=$!
install_node >/tmp/framefairy-setup-node.log 2>&1 &
node_job=$!
install_packages >/tmp/framefairy-setup-packages.log 2>&1 &
packages_job=$!
install_skills >/tmp/framefairy-setup-skills.log 2>&1 &
skills_job=$!

if wait "$go_job"; then
	log "Go ready: $(/usr/local/go/bin/go version)"
else
	log "Go failed, see /tmp/framefairy-setup-go.log:"
	tail -n 20 /tmp/framefairy-setup-go.log
fi
if wait "$node_job"; then
	log "Node ready: $(/usr/local/node/bin/node --version)"
else
	log "Node failed, see /tmp/framefairy-setup-node.log:"
	tail -n 20 /tmp/framefairy-setup-node.log
fi
if wait "$packages_job"; then
	log "system packages ready"
else
	log "system packages failed, see /tmp/framefairy-setup-packages.log:"
	tail -n 20 /tmp/framefairy-setup-packages.log
fi
if wait "$skills_job"; then
	log "skills ready: $(grep -c "^skills/" "${HOME:-/root}/.claude/skills/.framefairy-skills")"
else
	log "skills failed, see /tmp/framefairy-setup-skills.log:"
	tail -n 20 /tmp/framefairy-setup-skills.log
fi
exit 0
