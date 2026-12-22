# Built with deploy/ as the context, so the rules can be copied in.
FROM prom/prometheus:v3.17.0
COPY compose/prometheus/prometheus.yml /etc/prometheus/prometheus.yml
COPY rules /etc/prometheus/rules
