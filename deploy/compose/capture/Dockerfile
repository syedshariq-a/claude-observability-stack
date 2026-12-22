# The collector image has no shell, so the writable capture directory is made here.
FROM busybox:1.38.0 AS dirs
RUN mkdir -p /capture

FROM otel/opentelemetry-collector-contrib:0.167.0
COPY --from=dirs --chown=10001:10001 /capture /capture
COPY config.yaml /etc/otelcol-contrib/config.yaml
