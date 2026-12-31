---
title: Schedule calendar
description: Spot simultaneous backups, preview a time change and save one schedule rule.
---

Open **Overview → Schedule calendar** (`/backup/calendar`). It shows upcoming triggers for 28 days from today in the Master's time zone, seven days at a time. Viewers can browse and export. Operators and administrators can also edit schedules.

In **Backup Tasks**, select the next backup or check time to open that schedule. The task list uses your browser's local time. The calendar uses the Master's time zone. Repeated starts for one rule share a single set of actions. A preview compares the whole week.

<details>
<summary>Read a sample calendar with simultaneous starts and skipped backups</summary>

![Two backups at 12:00, two checks at 12:20 and dashed red borders on slots with skipped backups](/img/console/en/schedule-calendar.png)

In this example, the two 12:00 backups run on db-01 and db-02. Both 12:20 checks run on the Master. Simultaneous starts can involve different machines. A dashed red border marks a slot with at least one backup outside its maintenance window.

</details>

## Stagger two daily backups

Suppose the website and orders database both back up at 02:00 (`0 2 * * *`). After today's 02:45 website verification, move the website backup to 02:15.

1. Select **Simultaneous** and tomorrow's 02:00 slot in the heatmap. Open **2 at once** to see both tasks, including any hidden by task or node filters. Close the list.
2. On the website's **Backup** row, choose **Preview changes → +15 min**. The seven-day comparison updates automatically. Check that `15 2 * * *` falls inside the maintenance window and leaves enough time to finish before 02:45. Otherwise verification may use an older backup.
3. Choose **Open task editor**. In **Edit task schedule**, compare the old and new Cron expressions and first run times. Use **Back to preview** to revise. Only **Save task** updates the selected rule. The change lasts beyond the preview period.
4. After the calendar refreshes, choose **Reset filters** to see the new time. Check actual runs in **History** and [compare load](./monitoring). The backups can still overlap if the database backup takes more than 15 minutes.

If the save result is uncertain, choose **Refresh** and check the stored rule before trying again. If the task, rule or date range changed, refresh and start a new preview.

If **Edit backup task** was open when the schedule changed, saving the older form opens a comparison of the name, status, schedules and maintenance windows. **Keep draft** returns to your unsaved edits. **Discard and reload** replaces the entire draft with the saved version.

## Adjust a rule

- Simple schedules support shifts of ±5 or ±15 minutes within the same day or interval. For other changes, enter a Cron expression or choose **Custom**.
- A saved `@every` rule needs the scheduler's next registered trigger. If it is missing, the calendar flags the rule. The preview counts from now. Saving restarts the interval.
- Cron uses its specified time zone, if any. Check UTC offsets around clock changes. The Master applies [maintenance windows](../features/backup-types#schedule-and-maintenance-windows) to backups only. A manual backup task can still have scheduled checks. Disabled tasks have neither.

## Export a snapshot

Choose **Export calendar**, review the range and count, then **Download .ics**. The file includes matching times across all pages of the current seven days, narrowed by the selected date or slot. It excludes backups outside their window. Imported events do not update automatically.

Each export assigns new event IDs, even when the schedule is unchanged. Importing overlapping dates twice may create duplicate reminders. Use a dedicated BackupX calendar. Before importing a replacement, remove only the events from the previous import for the dates you are replacing.

Truncation disables export. Each request allows 12,000 triggers and each rule allows 1,500 per Master day. Select a task and choose **Load this task only**. If the result fits, you can export that task. Choose **Load all tasks** to check for simultaneous triggers across tasks.
