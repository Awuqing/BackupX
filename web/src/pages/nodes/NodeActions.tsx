import {
  Button,
  Dropdown,
  Menu,
  Modal,
  Message,
  Typography,
  Input,
  InputNumber,
} from '@arco-design/web-react'
import { useState } from 'react'
import { nodeNameError } from './node-names'
import { useTranslation } from 'react-i18next'
import { IconMore } from '../../components/icons'
import { updateNode, deleteNode, rotateNodeToken } from '../../services/nodes'
import type { NodeSummary } from '../../types/nodes'
import { resolveErrorMessage } from '../../utils/error'

interface ActionProps {
  node: NodeSummary
  onEdit: () => void
  onInstall: () => void
  onDeleted: () => void
}

export function NodeActions({ node, onEdit, onInstall, onDeleted }: ActionProps) {
  const { t } = useTranslation()
  const name = node.name
  function confirmRotation() {
    Modal.confirm({
      title: t('nodes.rotateConfirm', { name }),
      content: t('nodes.rotateHint'),
      okText: t('nodes.rotate'),
      cancelText: t('common.cancel'),
      onOk: async () => {
        try {
          const { newToken } = await rotateNodeToken(node.id)
          Modal.success({
            title: t('nodes.rotated'),
            content: (
              <div className="bx-stack">
                <span>{t('nodes.rotateHint')}</span>
                <Typography.Text code copyable style={{ wordBreak: 'break-all' }}>
                  {newToken}
                </Typography.Text>
              </div>
            ),
          })
        } catch (cause) {
          Message.error(resolveErrorMessage(cause, t('nodes.rotateFail')))
        }
      },
    })
  }
  function confirmDelete() {
    Modal.confirm({
      title: t('nodes.deleteTitle', { name }),
      content: t('nodes.deleteHint'),
      okText: t('common.delete'),
      okButtonProps: { status: 'danger' },
      cancelText: t('common.cancel'),
      onOk: async () => {
        try {
          await deleteNode(node.id)
          Message.success(t('nodes.deleted'))
          onDeleted()
        } catch (cause) {
          Message.error(resolveErrorMessage(cause, t('nodes.deleteFailed')))
        }
      },
    })
  }
  return (
    <Dropdown
      trigger="click"
      droplist={
        <Menu>
          <Menu.Item key="edit" onClick={onEdit}>
            {t('common.edit')}
          </Menu.Item>
          {!node.isLocal && (
            <Menu.Item key="install" onClick={onInstall}>
              {t('nodes.install')}
            </Menu.Item>
          )}
          {!node.isLocal && (
            <Menu.Item key="rotate" onClick={confirmRotation}>
              {t('nodes.rotate')}
            </Menu.Item>
          )}
          {!node.isLocal && (
            <Menu.Item
              key="delete"
              style={{ color: 'var(--color-danger-6)' }}
              onClick={confirmDelete}
            >
              {t('common.delete')}
            </Menu.Item>
          )}
        </Menu>
      }
    >
      <Button size="small" icon={<IconMore />} aria-label={t('nodes.manage', { name })} />
    </Dropdown>
  )
}

interface EditProps {
  node: NodeSummary
  onCancel: () => void
  onSaved: () => void
}

export function EditNodeModal({ node, onCancel, onSaved }: EditProps) {
  const { t } = useTranslation()
  const [name, setName] = useState(node.name)
  const [labels, setLabels] = useState(node.labels ?? '')
  const [limit, setLimit] = useState(node.maxConcurrent ?? 0)
  const [rate, setRate] = useState(node.bandwidthLimit ?? '')
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  async function save() {
    const issue = nodeNameError(name)
    if (issue) {
      setError(issue)
      return
    }
    if (saving) return
    setSaving(true)
    setError('')
    try {
      await updateNode(node.id, {
        name: name.trim(),
        labels: labels.trim(),
        maxConcurrent: limit,
        bandwidthLimit: rate.trim(),
      })
      Message.success(t('nodes.updated'))
      onSaved()
    } catch (cause) {
      setError(resolveErrorMessage(cause, t('nodes.failedUpdate')))
    } finally {
      setSaving(false)
    }
  }
  return (
    <Modal
      title={t('nodes.edit')}
      visible
      onCancel={onCancel}
      onOk={save}
      okText={t('common.save')}
      cancelText={t('common.cancel')}
      confirmLoading={saving}
      maskClosable={false}
      style={{ width: 'min(520px, calc(100vw - 24px))' }}
    >
      <div className="bx-stack" style={{ gap: 16 }}>
        <div className="bx-stack" style={{ width: '100%' }}>
          <label htmlFor="node-name">{t('nodes.label')}</label>
          <Input id="node-name" value={name} onChange={setName} />
        </div>
        <div className="bx-stack" style={{ width: '100%' }}>
          <label htmlFor="node-labels">{t('nodes.labels')}</label>
          <Input
            id="node-labels"
            maxLength={500}
            value={labels}
            placeholder="prod,db,high-mem"
            onChange={setLabels}
          />
          <div className="bx-muted">{t('nodes.labelHint')}</div>
        </div>
        <div className="bx-stack" style={{ width: '100%' }}>
          <label htmlFor="node-limit">{t('nodes.limit')}</label>
          <InputNumber
            id="node-limit"
            min={0}
            max={64}
            precision={0}
            value={limit}
            onChange={(value) => setLimit(value ?? 0)}
            style={{ width: '100%' }}
          />
          <div className="bx-muted">{t('nodes.limitHint')}</div>
        </div>
        <div className="bx-stack" style={{ width: '100%' }}>
          <label htmlFor="node-rate">{t('nodes.bandwidth')}</label>
          <Input id="node-rate" maxLength={32} value={rate} placeholder="10M" onChange={setRate} />
          <div className="bx-muted">{t('nodes.bandwidthHint')}</div>
        </div>
        {error && (
          <div role="alert" style={{ color: 'var(--color-danger-6)' }}>
            {error}
          </div>
        )}
      </div>
    </Modal>
  )
}
