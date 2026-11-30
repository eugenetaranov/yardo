# SolidCraft — parametric 3D CAD: model parts, then export STL, STEP, 3MF
# and more to ~/designs (tangency-labs; its CLI's MCP server, over stdio).
# It ships no image: mcp-sync builds one from its newest Linux release,
# checked against the release's SHA256SUMS.txt.
# https://github.com/tangency-labs/solidcraft
DESCRIPTION="SolidCraft: parametric 3D CAD — model parts, export STL, STEP and 3MF to /designs (the user's ~/designs)"
KIND=docker
IMAGE=yardo/solidcraft-mcp:latest
BUILD_FROM=tangency-labs/solidcraft
BUILD_ASSET="solidcraft-{version}-linux-{arch}.tar.gz"
# Writes only to /designs (your ~/designs, as you): --require-allow-path
# stops it when that isn't there rather than write to its scratch folder.
IMAGE_ARGS="mcp --headless --allow-path /designs --require-allow-path --compact"
MOUNT_DESIGNS=1
REQUIRED=""
# Nothing it does needs the network.
DOCKER_ARGS="--network none"
dockerfile() {
  cat <<'DOCKERFILE'
FROM debian:trixie-slim AS get
ARG URL SHA256
ADD $URL /release.tar.gz
RUN echo "$SHA256  /release.tar.gz" | sha256sum -c - \
 && mkdir /out \
 && tar -xzf /release.tar.gz -C /out --wildcards --strip-components=2 '*/bin/solidcraft-cli'

# Only the CLI (258 MB; libc is all it needs), not the desktop app.
FROM debian:trixie-slim
COPY --from=get /out/solidcraft-cli /usr/local/bin/solidcraft-cli
ENTRYPOINT ["solidcraft-cli"]
DOCKERFILE
}
skeleton() {
  echo "# SolidCraft needs no credentials. What it makes is in ~/designs."
}
