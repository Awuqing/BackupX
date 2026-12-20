import {
  Alert,
  Button,
  InputNumber,
  Select,
  Space,
  Switch,
  Typography,
} from '@arco-design/web-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import type { BackupMode, BackupTaskPayload } from '../../types/backup-tasks'
import type { StorageTargetSummary } from '../../types/storage-targets'
import { supportsDeepMode } from '../../utils/verification'
import { CronInput } from '../CronInput'
import { IconPlus } from '../icons'
import { StorageTargetName } from '../storage-targets/StorageTargetName'
import { VerificationModePicker } from '../verification-records/VerificationModePicker'
import { backupCompressionOptions, isFileBackupTask } from './field-config'
import { PolicySection } from './PolicySection'
import { RetentionFields } from './RetentionFields'
import { removeTargets, unavailableTargets, writeReplicasDirectly } from './task-destinations'
import { SchedulePreview } from './SchedulePreview'

interface Props {
  draft: BackupTaskPayload
  updateDraft: (patch: Partial<BackupTaskPayload>) => void
  storageTargets: StorageTargetSummary[]
  allTasks?: { id: number; name: string }[]
  taskId?: number
  usesAgent: boolean
  canVerify: boolean
  visible: boolean
  onCreateTarget?: () => void
}

export function TaskProtection({
  draft,
  updateDraft,
  storageTargets,
  allTasks,
  taskId,
  usesAgent,
  canVerify,
  visible,
  onCreateTarget,
}: Props) {
  const { t } = useTranslation()
  const targetLabel = (id: number) =>
    storageTargets.find((target) => target.id === id)?.name ?? '#' + id
  const unavailable = unavailableTargets(draft, storageTargets)
  const storageTargetOptions = useMemo(() => {
    const sorted = [...storageTargets].sort((a, b) => {
      if (a.starred !== b.starred) return a.starred ? -1 : 1
      return 0
    })
    return sorted.map((item) => ({
      label: <StorageTargetName name={item.name} starred={item.starred} />,
      value: item.id,
      disabled: !item.enabled,
    }))
  }, [storageTargets])

  return (
    <Space direction="vertical" size={14} className="bx-task-fields">
      <div>
        <div className="bx-policy-headline">
          <span>{t('backup.storageTarget')}</span>
          <Space align="center" size={8}>
            <Typography.Text>{t('taskForm.encrypt')}</Typography.Text>
            <Switch
              aria-label={t('taskForm.encrypt')}
              checked={draft.encrypt}
              onChange={(checked) => updateDraft({ encrypt: checked })}
            />
          </Space>
        </div>
        <div className="bx-task-targets">
          <Select
            aria-label={t('backup.storageTarget')}
            mode="multiple"
            value={draft.storageTargetIds?.length > 0 ? draft.storageTargetIds : undefined}
            placeholder={t('taskForm.chooseTargets')}
            options={storageTargetOptions}
            onChange={(values: number[]) =>
              updateDraft({
                storageTargetIds: values,
                storageTargetId: values[0] ?? 0,
                replicationTargetIds: draft.replicationTargetIds.filter(
                  (id) => !values.includes(id),
                ),
              })
            }
          />
          {onCreateTarget && (
            <Button type="outline" icon={<IconPlus />} onClick={onCreateTarget}>
              {t('taskForm.quickCreate')}
            </Button>
          )}
        </div>
        {unavailable.length > 0 && (
          <Alert
            type="warning"
            style={{ marginTop: 8 }}
            content={
              <div className="bx-stack">
                <span>
                  {t('taskForm.invalidTargets', {
                    names: unavailable.map(targetLabel).join(t('cron.separator')),
                  })}
                </span>
                <Button
                  size="small"
                  type="outline"
                  onClick={() => updateDraft(removeTargets(draft, unavailable))}
                >
                  {t('taskForm.removeUnavailable')}
                </Button>
              </div>
            }
          />
        )}
        {usesAgent ? (
          <Typography.Paragraph type="secondary" style={{ marginBottom: 0, marginTop: 4 }}>
            {t('taskForm.remoteHint')}
          </Typography.Paragraph>
        ) : null}
      </div>
      <div className="bx-task-pair">
        <div>
          <Typography.Text>{t('backup.compression')}</Typography.Text>
          <Select
            aria-label={t('backup.compression')}
            value={draft.compression}
            options={backupCompressionOptions(t)}
            onChange={(value) =>
              updateDraft({ compression: value as BackupTaskPayload['compression'] })
            }
          />
        </div>
        {isFileBackupTask(draft.type) && (
          <div>
            <Typography.Text>{t('backup.mode')}</Typography.Text>
            <Select
              aria-label={t('backup.mode')}
              value={draft.backupMode}
              options={[
                { label: t('taskForm.full'), value: 'full' },
                { label: t('taskForm.diff'), value: 'differential', disabled: usesAgent },
                { label: t('taskForm.cdc'), value: 'repository', disabled: usesAgent },
              ]}
              onChange={(value: BackupMode) => updateDraft({ backupMode: value })}
            />
          </div>
        )}
      </div>
      {isFileBackupTask(draft.type) && (
        <>
          {draft.backupMode === 'differential' && (
            <div>
              <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                {t('taskForm.diffHint')}
              </Typography.Text>
              <InputNumber
                style={{ width: '100%', marginTop: 4 }}
                aria-label={t('taskForm.daysFull')}
                precision={0}
                placeholder={t('taskForm.daysFull')}
                prefix={t('taskForm.fullInterval')}
                min={1}
                value={draft.diffFullIntervalDays}
                onChange={(value) => updateDraft({ diffFullIntervalDays: Number(value ?? 7) })}
              />
            </div>
          )}
          {draft.backupMode === 'repository' &&
            (draft.replicationTargetIds.length ? (
              <Alert
                type="warning"
                content={
                  <div className="bx-stack">
                    <span>
                      {t('taskForm.cdcReview', {
                        names: draft.replicationTargetIds
                          .map(targetLabel)
                          .join(t('cron.separator')),
                      })}
                    </span>
                    <div className="bx-actions">
                      <Button
                        size="small"
                        type="outline"
                        disabled={unavailable.length > 0}
                        onClick={() => updateDraft(writeReplicasDirectly(draft))}
                      >
                        {t('taskForm.cdcWrite')}
                      </Button>
                      <Button
                        size="small"
                        onClick={() => updateDraft({ replicationTargetIds: [] })}
                      >
                        {t('taskForm.cdcUnlink')}
                      </Button>
                    </div>
                  </div>
                }
              />
            ) : (
              <span className="bx-muted">{t('taskForm.cdcHint')}</span>
            ))}
        </>
      )}
      <RetentionFields taskId={taskId} value={draft} onChange={updateDraft} />

      <div className="bx-policy-options">
        <div className="bx-policy-verify">
          <div className="bx-policy-headline">
            <Typography.Text>{t('checks.schedule')}</Typography.Text>
            <Switch
              aria-label={t('checks.schedule')}
              disabled={!canVerify && !draft.verifyEnabled}
              checked={draft.verifyEnabled}
              onChange={(checked) => updateDraft({ verifyEnabled: checked })}
            />
          </div>
          {!canVerify && <Alert type="info" content={t('records.verifyUnsupported')} />}
          {draft.verifyEnabled && canVerify && (
            <>
              <div>
                <Typography.Text>{t('checks.cron')}</Typography.Text>
                <CronInput
                  allowManual={false}
                  value={draft.verifyCronExpr}
                  onChange={(value) => updateDraft({ verifyCronExpr: value })}
                />
                {visible && <SchedulePreview expr={draft.verifyCronExpr} />}
                <Typography.Paragraph type="secondary" style={{ marginBottom: 0, marginTop: 4 }}>
                  {t('checks.scheduleHint')}
                </Typography.Paragraph>
              </div>
              <VerificationModePicker
                taskType={draft.type}
                repository={draft.backupMode === 'repository'}
                value={draft.verifyMode}
                onChange={(verifyMode) => updateDraft({ verifyMode })}
              />
              {draft.verifyMode === 'deep' && supportsDeepMode(draft.type) && (
                <Alert type="info" content={t('checks.temporary')} />
              )}
            </>
          )}
        </div>
        <PolicySection
          title={t('menu.replication')}
          initiallyOpen={!!draft.replicationTargetIds.length}
          summary={
            draft.backupMode === 'repository'
              ? draft.replicationTargetIds.length
                ? t('taskForm.pendingChoice')
                : t('taskForm.multiTarget')
              : draft.replicationTargetIds.length
                ? t('taskForm.selectedCount', { count: draft.replicationTargetIds.length })
                : t('common.disabled')
          }
        >
          <div className="bx-policy-option">
            <Typography.Text>{t('taskForm.replicas')}</Typography.Text>
            <Select
              mode="multiple"
              style={{ width: '100%' }}
              allowClear
              aria-label={t('taskForm.replicas')}
              value={draft.replicationTargetIds}
              placeholder={t('taskForm.optionalReplicas')}
              options={storageTargetOptions.filter(
                (opt) => !(draft.storageTargetIds ?? []).includes(opt.value as number),
              )}
              disabled={draft.backupMode === 'repository'}
              onChange={(values: number[]) => updateDraft({ replicationTargetIds: values })}
            />
            <Typography.Paragraph type="secondary" style={{ marginBottom: 0, marginTop: 4 }}>
              {draft.backupMode === 'repository'
                ? t('taskForm.cdcReplicas')
                : t('taskForm.replicaHint')}
            </Typography.Paragraph>
          </div>
        </PolicySection>
        <PolicySection
          title={t('taskForm.dependencies')}
          initiallyOpen={!!draft.dependsOnTaskIds.length}
          summary={
            draft.dependsOnTaskIds.length
              ? t('taskForm.selectedCount', { count: draft.dependsOnTaskIds.length })
              : t('taskForm.independent')
          }
        >
          <div className="bx-policy-option">
            <Typography.Text>{t('taskForm.upstream')}</Typography.Text>
            <Select
              mode="multiple"
              style={{ width: '100%' }}
              aria-label={t('taskForm.upstream')}
              value={draft.dependsOnTaskIds}
              placeholder={t('taskForm.optionalUpstream')}
              options={(allTasks ?? [])
                .filter((task) => task.id !== taskId)
                .map((task) => ({ label: task.name, value: task.id }))}
              onChange={(values: number[]) => updateDraft({ dependsOnTaskIds: values })}
              allowClear
            />
            <Typography.Paragraph type="secondary" style={{ marginBottom: 0, marginTop: 4 }}>
              {t('taskForm.triggerHint')}
            </Typography.Paragraph>
          </div>
        </PolicySection>
        <PolicySection
          title={t('taskForm.alerts')}
          initiallyOpen={draft.slaHoursRpo > 0 || draft.alertOnConsecutiveFails > 1}
          summary={[
            draft.slaHoursRpo > 0
              ? 'RPO ' + t('backup.rpo', { hours: draft.slaHoursRpo })
              : t('backup.rpoNone'),
            draft.alertOnConsecutiveFails > 1
              ? t('backup.failures', { count: draft.alertOnConsecutiveFails })
              : t('taskForm.everyFailure'),
          ].join(' · ')}
        >
          <div className="bx-task-pair">
            <div className="bx-policy-option">
              <Typography.Text>{t('taskForm.rpo')}</Typography.Text>
              <InputNumber
                style={{ width: '100%' }}
                aria-label={t('taskForm.rpo')}
                precision={0}
                value={draft.slaHoursRpo}
                min={0}
                onChange={(value) => updateDraft({ slaHoursRpo: Number(value ?? 0) })}
              />
              <Typography.Paragraph type="secondary" style={{ marginBottom: 0, marginTop: 4 }}>
                {t('taskForm.rpoHint')}
              </Typography.Paragraph>
            </div>
            <div className="bx-policy-option">
              <Typography.Text>{t('taskForm.failures')}</Typography.Text>
              <InputNumber
                style={{ width: '100%' }}
                aria-label={t('taskForm.failures')}
                precision={0}
                value={draft.alertOnConsecutiveFails}
                min={1}
                max={20}
                onChange={(value) => updateDraft({ alertOnConsecutiveFails: Number(value ?? 1) })}
              />
              <Typography.Paragraph type="secondary" style={{ marginBottom: 0, marginTop: 4 }}>
                {t('taskForm.failHint')}
              </Typography.Paragraph>
            </div>
          </div>
        </PolicySection>
      </div>
    </Space>
  )
}
