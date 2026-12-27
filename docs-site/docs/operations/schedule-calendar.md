---
title: Schedule calendar
description: Find backups and checks due at the same second, preview a different Cron expression and confirm the next run.
---

Open **Overview → Schedule calendar** (`/backup/calendar`) to see upcoming backups and verification runs. The calendar starts today on the Master and covers 28 calendar days, seven at a time. Today's list only includes future triggers. Use **Backup Records** and **Verification** to investigate past runs.

## Find a busy time

Suppose the orders database and the website both back up at 02:00 every day. They write to the same storage target. A separate rule checks the website backup at 02:45.

1. Check the Master's time zone. If 02:00 has passed, choose tomorrow. Select a day or a time slot in the heatmap to see the individual triggers.
2. Filter for triggers due in the same second. Check the task names and execution locations. Switch between backups and verification, or narrow the view to one task or location.
3. Clear the filters to see what else is due. In a complete forecast, the same-second count includes all triggers eligible at that instant, even when a filter hides some of them. Backups outside their maintenance windows are excluded.
4. Check recent durations in **Backup Records**. A job that starts at 01:50 and runs for 20 minutes can overlap a 02:00 backup without appearing in the same-second count.

The calendar predicts trigger times. Actual concurrency depends on job duration, available capacity and node availability. A pool entry identifies the pool. The scheduler chooses the Agent when the job runs.

## Try a different time

Operators and administrators can preview one rule at a time. Viewers can inspect the schedule.

1. Select the website's **backup** rule and choose **Preview changes**. For this example both tasks use Master time. Change `0 2 * * *` to `25 2 * * *` to try 02:25 daily.
2. Compare the current and proposed triggers. Check that 02:25 falls inside the website's maintenance window and leaves enough time before 02:45. Verification uses the latest successful backup. If the new backup is still running, the check can cover an earlier one.
3. Check the transition as well as the recurring schedule. Moving tomorrow's start from 02:00 to 02:25 leaves 24 hours and 25 minutes between planned starts. A 24-hour recovery point objective (RPO) could be missed before the next success.
4. If the change fits, choose **Open task editor** to bring the proposed rule into the form. Review the task, the rule and its next triggers, then choose **Save task**. Previewing or opening the editor leaves the saved schedule unchanged.
5. Refresh the calendar and check the next date. After the run, match the backup ID in **Backup Records** to the one checked in **Verification**. Compare actual load with the previous run in [Monitoring and Alerts](./monitoring).

## Explain a missing or unexpected trigger

| What you see | What to check |
| --- | --- |
| A trigger falls on a different day | The calendar and maintenance windows follow the Master's clock. If Cron specifies a time zone, convert from that zone to Master time. For example, 02:00 at UTC+08:00 falls at 18:00 the previous day on a Master using UTC. Check the UTC offset around daylight saving changes. |
| A backup is marked outside its window | The Master skips that occurrence. A window from 01:00 to 03:00 includes 01:00 and excludes 03:00. The rule does not restrict verification. See [maintenance windows](../features/backup-types#schedule-and-maintenance-windows). |
| Only verification appears | An enabled task can have a manual backup and a separate verification schedule. Disabled tasks have no scheduled triggers. Manual starts and upstream success events cannot be predicted. |
| An interval has no next time | A saved `@every` rule needs the scheduler's next registered trigger. If it is missing, the calendar flags the rule and omits its occurrences. Check the task's registration. A preview starts a fresh interval from now. |
| Results are incomplete | Each request returns up to 12,000 triggers, with a limit of 1,500 per rule per day on the Master. If the calendar reports truncation, select a task, choose **Load this task only** and check for remaining warnings. That task's times alone cannot rule out simultaneous triggers elsewhere. |

## Share the schedule

1. Open the seven-day period you want to share. **Export calendar** includes matching upcoming triggers across all pages of the list within those seven days. It respects your filters and any selected day or heatmap slot. Clear those selections to include the full week.
2. Review any truncation warning before exporting. A partial forecast cannot give you a complete calendar. Backups outside maintenance windows are always excluded.
3. Choose **Export calendar** and import the `.ics` snapshot into a separate calendar. Imported events do not update automatically. After a schedule change, export again and replace the old snapshot.
