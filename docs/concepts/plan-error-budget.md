# Your plan limit is an error budget

A service with a 99.9 % availability target may fail 0.1 % of the time. That 0.1 % is its error budget. SRE practice watches how fast the budget is being spent, not just how much is left: spending it slowly is fine, and spending it fast is worth an alert while there is still time to react.

A Claude Code subscription has the same shape. Each usage window, the five-hour one and the weekly one, is a budget that resets at a known time. The question that matters during a session is not "how much have I used?" but "at this pace, will it last until the reset?"

This page shows the calculation with numbers. The decision behind it, and why the lookbacks are the length they are, is in [ADR 0006](../adr/0006-plan-error-budget.md).

## The four numbers

For one window, from the latest status line reading:

| Number | Formula | Meaning |
| --- | --- | --- |
| Remaining | `1 - used` | What is left of the window. |
| Sustainable rate | `remaining / time to reset` | The pace that uses exactly what is left by the reset. |
| Observed rate | `(used now - lowest used in the lookback) / lookback` | The pace over the recent past. |
| Burn ratio | `observed / sustainable` | Above 1, the window runs out before it resets. |

The observed rate uses the lowest reading in the lookback rather than the first. Within one window use only rises, so the two are the same, but the lowest one stays right when a reading arrives late or out of order. When the reset time changes inside the lookback, the observed rate for that lookback is left out, so a reset never reads as a burst of use.

## A worked example

It is 14:00. The five-hour window is 40 % used and resets at 16:30.

- Remaining: 60 points. Time to reset: 2.5 hours. **Sustainable rate: 24 points an hour.**
- The lowest reading in the last 15 minutes was 31 %: 9 points in a quarter of an hour is 36 points an hour. **Burn ratio over 15 minutes: 1.5.**
- In the last 5 minutes it was 36 %: 4 points in 5 minutes is 48 an hour. **Burn ratio over 5 minutes: 2.0.**
- In the last hour it was 10 %: 30 points an hour. **Burn ratio over an hour: 1.25.**

No alert fires: the fast-burn alert wants more than 3 over both 15 and 5 minutes, and the slow-burn alert wants more than 1.5 over both an hour and 15 minutes. But the pace is too fast to last, and the status line says so. At 36 points an hour, the 60 points left last 1 hour 40 minutes, which is before the reset (the weekly window is left out of these lines):

```text
Opus | 5h 40% (out in 1h40m, resets in 2h30m)
```

Then a large refactor starts. At 14:05 the window is 52 % used, up from 40 % at 14:01: 12 points in 5 minutes.

- Remaining: 48 points, 2 hours 25 minutes to the reset. Sustainable rate: about 19.9 points an hour.
- Over 5 minutes: 144 points an hour. **Burn ratio 7.25.**
- Over 15 minutes, from a lowest reading of 35 %: 68 points an hour. **Burn ratio 3.4.**

Both are above 3. If that holds for two minutes, `PlanBudgetFastBurn` fires. The window would run out in about 42 minutes, and the status line leads with the alert:

```text
⚠ PlanBudgetFastBurn | Opus | 5h 52% (out in 42m, resets in 2h25m)
```

The numbers on this page are checked by `TestWorkedExample` in `internal/budget`.

## The weekly window

The same calculation applies to the weekly window, with longer lookbacks of 24 and 4 hours. On another day, with 4 days 6 hours left and 30 % used, the sustainable rate is about 0.69 points an hour. A whole day of use that took it from 14 % to 30 % is 0.67 points an hour: a burn ratio of 0.97, on pace. If the last 4 hours went from 26 % to 30 %, that is a burn ratio of 1.46 over 4 hours: fast, but not over both lookbacks, so `PlanBudgetWeeklyBurn` waits for a day that is fast too.

## Where each number is

- **Status line:** use, time to reset and projected exhaustion for each window, and the names of firing plan alerts. See the [status line reference](../reference/statusline.md).
- **Prometheus:** the recording rules in [`deploy/rules/plan-budget.yml`](../../deploy/rules/plan-budget.yml), named `cos:plan_*`, one series per window.
- **Alertmanager:** the alerts, labelled `component="plan-budget"`. Nothing is sent anywhere by default.

## Limits

- Readings exist only while Claude Code runs, and every alert needs a reading less than five minutes old. Use on claude.ai counts against the same windows, but shows up only at the next reading.
- Whole percents make short lookbacks coarse: one point more or less in a 5-minute lookback changes its rate by 12 points an hour. The alerts need both lookbacks above the threshold, and the fast-burn alert must hold for two minutes, so a single point does not fire it.
- A projection is a straight line from the recent pace. It is a warning, not a forecast.
