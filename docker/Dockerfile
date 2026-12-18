# Glibc is required for Factorio Server binaries to run
ARG BASE_IMAGE=ubuntu
FROM ${BASE_IMAGE}

ENV FACTORIO_VERSION=stable \
    MANAGER_VERSION=0.10.1 \
    RCON_PASS=""


# Data lives in volumes you map yourself (see docker/README.md); no VOLUME instructions on
# purpose: they create anonymous volumes when unmapped and hide where data is stored.
EXPOSE 80/tcp 34197/udp

RUN export DEBIAN_FRONTEND=noninteractive \
    && apt-get update && apt-get install -y --no-install-recommends ca-certificates curl tar xz-utils unzip jq tzdata && rm -rf /var/lib/apt/lists/*

WORKDIR /opt

# Install FSM
RUN curl --location "https://github.com/OpenFactorioServerManager/factorio-server-manager/releases/download/$MANAGER_VERSION/factorio-server-manager-linux-$MANAGER_VERSION.zip" \
         --output /tmp/factorio-server-manager-linux_${MANAGER_VERSION}.zip \
    && unzip /tmp/factorio-server-manager-linux_${MANAGER_VERSION}.zip \
    && rm /tmp/factorio-server-manager-linux_${MANAGER_VERSION}.zip \
    && mv factorio-server-manager fsm

COPY ./entrypoint.sh /opt/entrypoint.sh

ENTRYPOINT ["/opt/entrypoint.sh"]
