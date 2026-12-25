# rig-roll in a container, with everything its members need: Pi, Node, git,
# Go (for check commands and for rebuilding rig-roll) and a browser for page
# checks. Run it with docker compose (see the README, "With Docker").
#
# The secret that signs Pi in is never part of the image: it is made inside
# the running container and kept in a named volume.

ARG GO_VERSION=1.27

# --- rig-roll, built from this source ---
FROM golang:${GO_VERSION}-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# -trimpath: the image never takes its build folder for a checkout, so a
# container without rig-roll's source mounted offers no Rebuild.
# The version comes from .git here. Without one that git can read (a download
# with no git, or a git worktree) the image builds and says "unknown".
RUN vcs=auto; git status >/dev/null 2>&1 || vcs=false; \
    CGO_ENABLED=0 go build -trimpath -buildvcs=$vcs -o /out/rig-roll .

# --- the image ---
FROM golang:${GO_VERSION}-bookworm
ARG UID=1000
ARG GID=1000
ARG PI_VERSION=1.11.0
ARG PLAYWRIGHT_CLI_VERSION=0.1.26

COPY --from=node:22-bookworm-slim /usr/local/bin/node /usr/local/bin/node
COPY --from=node:22-bookworm-slim /usr/local/lib/node_modules/npm /usr/local/lib/node_modules/npm
RUN ln -s ../lib/node_modules/npm/bin/npm-cli.js /usr/local/bin/npm \
 && ln -s ../lib/node_modules/npm/bin/npx-cli.js /usr/local/bin/npx \
 && apt-get update \
 && apt-get install -y --no-install-recommends git openssh-client tini ca-certificates less procps ripgrep fd-find python3-pip python3-venv \
 && ln -s /usr/bin/fdfind /usr/local/bin/fd \
 && rm -rf /var/lib/apt/lists/* \
 && git config --system --add safe.directory '*'

# Pi (it finds rg and fd above, so it downloads nothing at its first start),
# and Playwright's command line with Chromium for the members' browser.
ENV PLAYWRIGHT_BROWSERS_PATH=/opt/playwright PLAYWRIGHT_MCP_BROWSER=chromium
RUN npm install -g --ignore-scripts @earendil-works/pi-coding-agent@${PI_VERSION} @playwright/cli@${PLAYWRIGHT_CLI_VERSION} \
 && playwright-cli install-browser chromium --with-deps \
 && rm -rf /var/lib/apt/lists/* /root/.npm \
 && chmod -R a+rX /opt/playwright

# The owner's own Debian packages (RIGROLL_PACKAGES in .env): members have no
# root and cannot add them. Before rig-roll is copied in, so that an update of
# rig-roll alone does not install them again.
ARG RIGROLL_PACKAGES=
RUN if [ -n "$RIGROLL_PACKAGES" ]; then apt-get update && apt-get install -y --no-install-recommends $RIGROLL_PACKAGES && rm -rf /var/lib/apt/lists/*; fi

# A user of its own, so files rig-roll makes in a folder of the host are not
# owned by root there. UID and GID can be set to the host user's.
RUN groupadd -g ${GID} rigroll \
 && useradd -m -u ${UID} -g ${GID} -s /bin/bash rigroll \
 && mkdir -p /projects /home/rigroll/.rig-roll /home/rigroll/.pi /home/rigroll/.impeccable /home/rigroll/bin /home/rigroll/go /home/rigroll/.cache \
 && chown -R rigroll:rigroll /projects /home/rigroll

COPY --from=build /out/rig-roll /usr/local/bin/rig-roll
COPY docker/entrypoint.sh /usr/local/bin/rig-roll-docker
RUN chmod 755 /usr/local/bin/rig-roll-docker

USER rigroll
ENV HOME=/home/rigroll \
    RIGROLL_HOME=/home/rigroll/.rig-roll \
    RIGROLL_DOCKER=1 \
    GOPATH=/home/rigroll/go \
    GOCACHE=/home/rigroll/.cache/go-build \
    GOTOOLCHAIN=local \
    NPM_CONFIG_PREFIX=/home/rigroll/.local \
    PIP_BREAK_SYSTEM_PACKAGES=1 \
    PATH=/usr/local/go/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin:/home/rigroll/.cargo/bin:/home/rigroll/.local/bin:/home/rigroll/go/bin
# The home folder is a volume, so the image's programs come first on PATH: an
# older copy kept there never hides what a new image brings.
# The module cache the development way builds with starts filled.
COPY --chown=rigroll:rigroll go.mod go.sum /tmp/mods/
RUN cd /tmp/mods && go mod download && rm -rf /tmp/mods
WORKDIR /projects
EXPOSE 4600
ENTRYPOINT ["/usr/bin/tini", "--", "/usr/local/bin/rig-roll-docker"]
CMD ["serve", "--listen", "0.0.0.0:4600", "--allow-host", "127.0.0.1:4600"]
