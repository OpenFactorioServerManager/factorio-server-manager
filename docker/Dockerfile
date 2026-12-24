# Glibc is required for Factorio Server binaries to run
ARG BASE_IMAGE=ubuntu:24.04
FROM ${BASE_IMAGE}

ENV FACTORIO_VERSION=stable \
    MANAGER_VERSION=0.11.1 \
    RCON_PASS="" \
    FSM_LISTEN_URL_FILE=/tmp/fsm-listen-url

VOLUME /opt/fsm-data /opt/factorio/saves /opt/factorio/mods /opt/factorio/config

EXPOSE 80/tcp 34197/udp

RUN export DEBIAN_FRONTEND=noninteractive \
    && apt-get update && apt-get install -y --no-install-recommends ca-certificates curl tar xz-utils unzip jq tzdata && rm -rf /var/lib/apt/lists/*

WORKDIR /opt

# Install FSM
RUN curl --fail --location "https://github.com/OpenFactorioServerManager/factorio-server-manager/releases/download/$MANAGER_VERSION/factorio-server-manager-linux-$MANAGER_VERSION.zip" \
         --output /tmp/factorio-server-manager-linux_${MANAGER_VERSION}.zip \
    && unzip /tmp/factorio-server-manager-linux_${MANAGER_VERSION}.zip \
    && rm /tmp/factorio-server-manager-linux_${MANAGER_VERSION}.zip \
    && mv factorio-server-manager fsm

COPY ./entrypoint.sh /opt/entrypoint.sh
COPY ./healthcheck.sh /opt/healthcheck.sh

# Healthy once the web UI answers (healthcheck.sh: on the URL the manager writes to FSM_LISTEN_URL_FILE).
# The start period covers the Factorio download on the first start.
HEALTHCHECK --interval=30s --timeout=5s --start-period=5m --retries=3 CMD ["/opt/healthcheck.sh"]

ENTRYPOINT ["/opt/entrypoint.sh"]
