# Send plan alerts somewhere

By default the plan alerts go nowhere: Alertmanager has a single receiver, `none`, and firing alerts show only in the status line and in Grafana. This guide sends them to a webhook as well.

The stack's config files are built into its images, so a change takes effect when the stack is rebuilt.

## Add a receiver

Edit [`deploy/compose/alertmanager/alertmanager.yml`](../../deploy/compose/alertmanager/alertmanager.yml). This example sends the critical plan alerts, a fast burn and 95 % use, to a webhook, and leaves the rest where they were:

```yaml
route:
  receiver: none
  group_by: [alertname, window]
  group_wait: 10s
  group_interval: 1m
  repeat_interval: 4h
  routes:
    - matchers: [component="plan-budget", severity="critical"]
      receiver: webhook
receivers:
  - name: none
  - name: webhook
    webhook_configs:
      - url: http://host.docker.internal:8080/alert
        send_resolved: true
```

Keep the `inhibit_rules` section as it is: it stops the slow-burn alert from firing alongside the fast one.

The URL is reached from inside the Alertmanager container, so `127.0.0.1` is the container itself. The compose file maps `host.docker.internal` to the host for the Alertmanager service, so a receiver running on your machine is reachable at that name with Docker Desktop, Colima and Docker Engine alike. On Linux, the receiver must listen on the Docker bridge address or on all addresses, not only on `127.0.0.1`.

Alertmanager posts JSON in its [webhook format](https://prometheus.io/docs/alerting/latest/configuration/#webhook_config). Each alert has the labels `alertname`, `window` (`5h` or `7d`), `severity` and `component="plan-budget"`, and the annotations `summary` and `description`. Alertmanager also has receivers for Slack, PagerDuty, email, Telegram and others; its [configuration reference](https://prometheus.io/docs/alerting/latest/configuration/#receiver-integration-settings) lists them.

## Check and apply

```bash
just check-config
```

```bash
just stack-up
```

`just check-config` runs `amtool check-config` on the file. `just stack-up` rebuilds the Alertmanager image and restarts it. Stored metrics and logs stay in their volumes.

## Which alerts there are

| Alert | Severity | Fires when |
| --- | --- | --- |
| `PlanBudgetFastBurn` | critical | the 5-hour window is burning more than 3 times faster than it can last, over 15 and 5 minutes, for 2 minutes |
| `PlanBudgetSlowBurn` | warning | the 5-hour window is burning more than 1.5 times faster, over an hour and 15 minutes, for 2 minutes |
| `PlanBudgetWeeklyBurn` | warning | the weekly window is burning more than 1.5 times faster, over 24 and 4 hours, for 2 minutes |
| `PlanBudgetUsed80` | warning | a window that has not reset yet is 80 % used |
| `PlanBudgetUsed95` | critical | a window that has not reset yet is 95 % used |

Every alert needs a status line reading less than five minutes old, so none fires while Claude Code is closed. [Your plan limit is an error budget](../concepts/plan-error-budget.md) explains the burn ratio with numbers.
