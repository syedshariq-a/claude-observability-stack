# Built with deploy/ as the context, so the generated dashboards can be copied in.
FROM grafana/grafana:13.4.0
COPY compose/grafana/provisioning /etc/grafana/provisioning
COPY dashboards /etc/grafana/dashboards
COPY --chmod=755 compose/grafana/entrypoint.sh /cos-entrypoint.sh
ENTRYPOINT ["/cos-entrypoint.sh"]
