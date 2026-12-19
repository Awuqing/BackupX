import { Button, Input, Modal, Spin } from '@arco-design/web-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { listNodeDirectory } from '../../services/nodes'
import type { DirEntry } from '../../types/nodes'
import { formatBytes } from '../../utils/format'
import {
  IconCheckCircle,
  IconFile,
  IconFolder,
  IconFolderAdd,
  IconRefresh,
  IconSearch,
} from '../icons'
import { parentDirectory, startDirectory } from './directory-path'
import './directory-picker.css'

interface DirectoryPickerProps {
  value: string
  onChange: (path: string) => void
  placeholder?: string
  mode?: 'directory' | 'file'
  nodeId?: number
}

export function DirectoryPicker(props: DirectoryPickerProps) {
  return <PathInput key={`${props.nodeId}-${props.mode}`} {...props} />
}

function PathInput({
  value,
  onChange,
  placeholder,
  mode = 'directory',
  nodeId,
}: DirectoryPickerProps) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const file = mode === 'file'
  return (
    <>
      <div className="bx-path-input">
        <Input
          value={value}
          placeholder={placeholder}
          aria-label={placeholder || t(file ? 'pathPicker.file' : 'pathPicker.directory')}
          allowClear
          onChange={onChange}
          onKeyDown={(event) => {
            if (event.key === 'Enter' && !event.nativeEvent.isComposing) {
              event.preventDefault()
              if (value.trim()) onChange(value.trim())
            }
          }}
        />
        {nodeId !== undefined && (
          <Button type="outline" onClick={() => setOpen(true)} icon={<IconFolderAdd />}>
            {t('pathPicker.browse')}
          </Button>
        )}
      </div>
      {open && nodeId !== undefined && (
        <PathBrowser
          value={value}
          nodeId={nodeId}
          file={file}
          onClose={() => setOpen(false)}
          onChange={onChange}
        />
      )}
    </>
  )
}

interface BrowserProps {
  value: string
  nodeId: number
  file: boolean
  onClose: () => void
  onChange: (path: string) => void
}

function PathBrowser({ value, nodeId, file, onClose, onChange }: BrowserProps) {
  const { t } = useTranslation()
  const [directory, setDirectory] = useState(() => startDirectory(value, file))
  const [entries, setEntries] = useState<DirEntry[]>([])
  const [status, setStatus] = useState<'loading' | 'ready' | 'failed'>('loading')
  const [filter, setFilter] = useState('')
  const [selected, setSelected] = useState(file ? value.trim() : '')
  const [refresh, setRefresh] = useState(0)
  const parent = parentDirectory(directory)
  const query = filter.trim().toLowerCase()
  const matches = entries.filter((entry) => entry.name.toLowerCase().includes(query))
  const selectedFile = file && matches.find((entry) => !entry.isDir && entry.path === selected)
  const chosen = file
    ? selectedFile
      ? selected
      : ''
    : parent || directory === value.trim()
      ? directory
      : ''
  const canConfirm = status === 'ready' && !!chosen

  useEffect(() => {
    const controller = new AbortController()
    listNodeDirectory(nodeId, directory, controller.signal)
      .then((items) => {
        if (controller.signal.aborted) return
        setEntries(items.filter((entry) => file || entry.isDir))
        setStatus('ready')
      })
      .catch(() => {
        if (!controller.signal.aborted) setStatus('failed')
      })
    return () => controller.abort()
  }, [directory, file, nodeId, refresh])

  function navigate(path: string) {
    setStatus('loading')
    setSelected('')
    setEntries([])
    setFilter('')
    if (path === directory) setRefresh((value) => value + 1)
    else setDirectory(path)
  }

  return (
    <Modal
      visible
      title={t(file ? 'pathPicker.file' : 'pathPicker.directory')}
      onCancel={onClose}
      onOk={() => {
        if (!canConfirm) return
        onChange(chosen)
        onClose()
      }}
      okText={t(file ? 'pathPicker.chooseFile' : 'pathPicker.chooseDirectory')}
      cancelText={t('common.cancel')}
      style={{ width: 'min(600px, calc(100% - 24px))' }}
      okButtonProps={{ disabled: !canConfirm }}
      focusLock
    >
      <div className="bx-path-browser">
        <div className="bx-path-navigation">
          <Button
            type="text"
            size="small"
            disabled={!parent}
            onClick={() => parent && navigate(parent)}
          >
            {t('pathPicker.parent')}
          </Button>
          <span dir="auto">{directory}</span>
          <Button
            aria-label={t('common.refresh')}
            size="small"
            type="text"
            icon={<IconRefresh />}
            onClick={() => navigate(directory)}
            disabled={status === 'loading'}
          />
        </div>
        <Input
          aria-label={t('pathPicker.filter')}
          placeholder={t('pathPicker.filter')}
          prefix={<IconSearch />}
          allowClear
          value={filter}
          onChange={setFilter}
        />
        <div className="bx-path-results" aria-busy={status === 'loading'} key={directory}>
          {status === 'loading' && (
            <div className="bx-path-message" role="status">
              <Spin size={18} />
              {t('pathPicker.loading')}
            </div>
          )}
          {status === 'failed' && (
            <div role="alert" className="bx-path-message">
              {t('pathPicker.failed')}
              <Button onClick={() => navigate(directory)}>{t('common.retry')}</Button>
            </div>
          )}
          {status === 'ready' && !matches.length && (
            <div role="status" className="bx-path-message">
              {t(
                query
                  ? 'pathPicker.noMatches'
                  : file
                    ? 'pathPicker.empty'
                    : 'pathPicker.noSubfolders',
              )}
            </div>
          )}
          {matches.map((entry) => {
            const picked = !entry.isDir && entry.path === selected
            return (
              <button
                key={entry.path}
                type="button"
                className="bx-path-entry"
                aria-pressed={entry.isDir ? undefined : picked}
                aria-label={t(entry.isDir ? 'pathPicker.open' : 'pathPicker.select', {
                  name: entry.name,
                })}
                onClick={() => (entry.isDir ? navigate(entry.path) : setSelected(entry.path))}
              >
                {entry.isDir ? <IconFolder /> : <IconFile />}
                <span dir="auto">{entry.name}</span>
                {entry.isDir ? (
                  <span aria-hidden="true">›</span>
                ) : picked ? (
                  <IconCheckCircle />
                ) : (
                  <span>{formatBytes(entry.size)}</span>
                )}
              </button>
            )
          })}
        </div>
        <div className="bx-path-selection" role="status">
          {canConfirm
            ? t('pathPicker.selection', { path: chosen })
            : t(file ? 'pathPicker.fileHint' : 'pathPicker.directoryHint')}
        </div>
      </div>
    </Modal>
  )
}
