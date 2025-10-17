FROM debian:bookworm-slim

ARG GO_VERSION=1.22.6
RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates curl git make jq gnupg lsb-release && \
    curl -fsSL https://go.dev/dl/go${GO_VERSION}.linux-amd64.tar.gz -o /tmp/go.tgz && \
    tar -C /usr/local -xzf /tmp/go.tgz && \
    rm /tmp/go.tgz && \
    mkdir -p /usr/local/docker-cli && \
    curl -fsSL https://download.docker.com/linux/static/stable/x86_64/docker-25.0.5.tgz -o /tmp/docker.tgz && \
    tar -C /usr/local/docker-cli -xzf /tmp/docker.tgz && \
    ln -s /usr/local/docker-cli/docker/* /usr/bin/ && \
    rm /tmp/docker.tgz && \
    useradd -m vscode && \
    apt-get clean && rm -rf /var/lib/apt/lists/*
ENV PATH="/usr/local/go/bin:${PATH}"
USER vscode
WORKDIR /workspace
