# 0006: Plan limits as error budgets, with lookbacks long enough for whole percents

Status: accepted, 2026-12-22

## Context

A Claude Code subscription has two usage windows: one that resets five hours after it starts, and a weekly one. The status line reports how much of each is used and when it resets ([status line](../reference/statusline.md)). That is an error budget with a fixed reset: what is left, `1 - used`, has to last until the reset. The alerting question from SRE practice carries over unchanged: is the budget being spent faster than it can last, both over a long lookback, so that it matters, and over a short one, so that it is still happening?

Three facts about the data shape the design:

- **Use is a whole percent.** In every recorded status line, `used_percentage` was an integer. A lookback sees a rise only once use crosses the next percent.
- **Readings come only while Claude Code runs.** The status line runs after each response, so there are no readings at all when nobody is using it.
- **The window is shared.** Use on claude.ai counts against the same windows, so use can jump between two readings, and a window can reset with use already above zero.

## Decision

Everything is computed per window from the latest reading:

- remaining `b = 1 - used`, time to reset `T = resets_at - now`;
- sustainable rate `s = b / T`, the rate that uses exactly what is left by the reset;
- observed rate over a lookback `w`: `(used - lowest used in w) / w`, left out when the reset time changed inside `w`;
- burn ratio: observed over sustainable. Above 1, the window runs out before it resets.

The alerts:

| Alert | Window | Burn ratio above | Long and short lookback | For |
| --- | --- | --- | --- | --- |
| `PlanBudgetFastBurn` | 5-hour | 3 | 15 min and 5 min | 2 min |
| `PlanBudgetSlowBurn` | 5-hour | 1.5 | 1 h and 15 min | 10 min |
| `PlanBudgetWeeklyBurn` | weekly | 1.5 | 24 h and 4 h | 30 min |
| `PlanBudgetUsed80` | either | use at 80 % | none | none |
| `PlanBudgetUsed95` | either | use at 95 % | none | none |

Every alert also requires a reading less than five minutes old, and carries `component="plan-budget"`, which is how the status line finds them. Alertmanager hides the slow-burn alert while the fast one fires, and the 80 % alert while the 95 % one fires.

The lookbacks follow from whole percents. At the start of a 5-hour window the sustainable rate is 20 points an hour; three times that is a point a minute, so the 5-minute lookback sees about five points of rise. At the start of a week it is about 0.6 points an hour, and 1.5 times that is under a point an hour. A 30-minute lookback, the usual short window for a slow burn, would mostly see no rise at all and then jump to a burn ratio of 3 when one point ticks over. So the weekly lookbacks are 4 and 24 hours, which see about 4 and 21 points.

The same calculation is written twice: as Prometheus recording rules, for alerts and dashboards, and in Go (`internal/budget`), for the status line and `cos report`. Shared scenarios in Go generate the promtool unit tests, with the values the Go code computes as the expected results, so the two cannot drift apart without CI failing.

## Consequences

- An alert needs Claude Code to be running. A burn that happens on claude.ai alone shows up only at the next reading. That is acceptable: the alerts are about the pace of the session in progress.
- Quantization costs accuracy. The lowest reading in a lookback can be up to a point below the true use at its start, so a short lookback can read up to about 20 % high. The `for` durations absorb single-point jumps.
- The weekly burn alert reacts slowly: a burn has to last a large part of a day before the 24-hour lookback crosses 1.5. Sprints within a day are what the 5-hour alerts are for.
- A reset inside a lookback hides that lookback's rate until it has passed. Right after a reset, the fast-burn alert cannot fire for 15 minutes.
- When nothing is left, the sustainable rate is 0 and any further use is an infinite burn ratio, so the fast-burn alert fires along with `PlanBudgetUsed95`.
