import { Input, Modal, Spin } from '@arco-design/web-react'
import { useEffect, useId, useRef, useState, type KeyboardEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router-dom'
import { IconDesktop, IconFile, IconHistory, IconSearch, IconStorage } from '../icons'
import { globalSearch, type SearchKind, type SearchResult } from '../../services/search'
import './global-search.css'

const kinds = {
  task: { label: 'menu.backupTasks', icon: <IconFile />, url: '/backup/tasks?taskId=' },
  record: { label: 'menu.backupRecords', icon: <IconHistory />, url: '/backup/records?recordId=' },
  storage: {
    label: 'menu.storageTargets',
    icon: <IconStorage />,
    url: '/storage-targets?storageTargetId=',
  },
  node: { label: 'menu.nodes', icon: <IconDesktop />, url: '/nodes?nodeId=' },
}

interface Option {
  kind: SearchKind
  title: string
  subtitle?: string
  url: string
}

function searchOptions(result: SearchResult): Option[] {
  return [...result.tasks, ...result.records, ...result.storage, ...result.nodes].map((item) => ({
    kind: item.kind,
    title: item.title || '#' + item.id,
    subtitle: [item.subtitle, '#' + item.id].filter(Boolean).join(' · '),
    url: kinds[item.kind].url + item.id,
  }))
}

export function GlobalSearch() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const listId = useId()
  const [visible, setVisible] = useState(false)
  const [query, setQuery] = useState('')
  const [active, setActive] = useState(0)
  const [result, setResult] = useState<SearchResult>()
  const [failed, setFailed] = useState(false)
  const [retry, setRetry] = useState(0)
  const list = useRef<HTMLDivElement>(null)
  const term = query.trim()
  const quick: Option[] = [
    { kind: 'record', title: t('menu.fileRecovery'), url: '/restore/files' },
    { kind: 'task', title: t('menu.scheduleCalendar'), url: '/backup/calendar' },
    { kind: 'record', title: t('dashboard.failedRecords'), url: '/backup/records?status=failed' },
    {
      kind: 'task',
      title: t('dashboard.noVerification'),
      url: '/backup/tasks?protection=noVerification',
    },
    { kind: 'storage', title: t('search.risk'), url: '/storage-targets?view=attention' },
    { kind: 'node', title: t('dashboard.offline'), url: '/nodes?view=offline' },
  ]
  const items = term ? (result ? searchOptions(result) : []) : quick
  const pending = Boolean(term && !result && !failed)
  const unavailable = result?.unavailable?.map((kind) => t(kinds[kind].label)) ?? []
  const selected = items[active]

  useEffect(() => {
    function open(event: globalThis.KeyboardEvent) {
      if (
        (event.metaKey || event.ctrlKey) &&
        event.key.toLowerCase() === 'k' &&
        !event.isComposing
      ) {
        event.preventDefault()
        setVisible(true)
      }
    }
    window.addEventListener('keydown', open)
    return () => window.removeEventListener('keydown', open)
  }, [])

  useEffect(() => {
    if (!visible || !term) return
    const controller = new AbortController()
    const timer = window.setTimeout(() => {
      void globalSearch(term, controller.signal)
        .then((data) => {
          if (!controller.signal.aborted) setResult(data)
        })
        .catch(() => {
          if (!controller.signal.aborted) setFailed(true)
        })
    }, 300)
    return () => {
      window.clearTimeout(timer)
      controller.abort()
    }
  }, [visible, term, retry])

  function resetResults() {
    setResult(undefined)
    setFailed(false)
    setActive(0)
    if (list.current) list.current.scrollTop = 0
  }
  function close() {
    setVisible(false)
    setQuery('')
    resetResults()
  }
  function openItem(item: Option) {
    close()
    navigate(item.url)
  }

  function move(event: KeyboardEvent<HTMLInputElement>) {
    if (event.nativeEvent.isComposing || !items.length) return
    if (event.key === 'Enter' && selected) {
      event.preventDefault()
      openItem(selected)
    } else if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault()
      const delta = event.key === 'ArrowDown' ? 1 : -1
      const next = (active + items.length + delta) % items.length
      setActive(next)
      list.current?.children[next]?.scrollIntoView?.({ block: 'nearest' })
    }
  }

  const message = failed
    ? t('search.failed')
    : pending
      ? t('search.loading')
      : !term
        ? t('search.shortcuts')
        : items.length
          ? t('search.total', { count: items.length })
          : unavailable.length
            ? ''
            : t('search.empty')
  return (
    <>
      <button
        type="button"
        className="bx-search-trigger"
        aria-label={t('common.search')}
        aria-keyshortcuts="Control+k Meta+k"
        onClick={() => setVisible(true)}
      >
        <IconSearch />
        <span>{t('common.search')}</span>
        <kbd>Ctrl K</kbd>
      </button>
      <Modal
        visible={visible}
        title={t('search.title')}
        footer={null}
        onCancel={close}
        className="bx-search-modal"
        style={{ width: 'min(620px, calc(100vw - 24px))' }}
        unmountOnExit
      >
        <Input
          autoFocus
          size="large"
          value={query}
          prefix={<IconSearch />}
          allowClear
          role="combobox"
          aria-label={t('search.title')}
          aria-expanded={!!items.length}
          aria-autocomplete="list"
          aria-controls={listId}
          aria-activedescendant={selected ? listId + '-' + active : undefined}
          placeholder={t('search.placeholder')}
          onKeyDown={move}
          onChange={(value) => {
            if (value.trim() !== term) resetResults()
            setQuery(value)
          }}
        />
        <div className="bx-search-note">{t('search.hint')}</div>
        <div className="bx-search-status" role="status">
          {pending && <Spin size={14} />}
          {message}
          {!!unavailable.length && (
            <span>{t('search.partial', { sources: unavailable.join(' / ') })}</span>
          )}
          {(failed || !!unavailable.length) && (
            <button
              type="button"
              className="bx-link"
              onClick={() => {
                resetResults()
                setRetry((value) => value + 1)
              }}
            >
              {t('common.retry')}
            </button>
          )}
        </div>
        <div
          ref={list}
          id={listId}
          role="listbox"
          aria-label={t('search.title')}
          className="bx-search-list"
        >
          {items.map((item, i) => {
            const kind = kinds[item.kind]
            return (
              <button
                type="button"
                key={item.url}
                id={listId + '-' + i}
                role="option"
                aria-selected={i === active}
                tabIndex={-1}
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => openItem(item)}
                onMouseMove={() => {
                  if (i !== active) setActive(i)
                }}
              >
                {kind.icon}
                <span className="bx-search-title">
                  {item.title}
                  {item.subtitle && <small>{item.subtitle}</small>}
                </span>
                <span className="bx-search-kind">{t(kind.label)}</span>
              </button>
            )
          })}
        </div>
        <div className="bx-search-keys">{t('search.keyboard')}</div>
      </Modal>
    </>
  )
}
