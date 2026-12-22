FROM grafana/loki:3.7.11
# The Loki image has no shell or HTTP client. The static (musl) busybox wget lets compose
# wait until Loki is ready, which is about 15 seconds after it starts.
COPY --from=busybox:1.38.0-musl /bin/wget /usr/local/bin/wget
COPY config.yaml /etc/loki/local-config.yaml
