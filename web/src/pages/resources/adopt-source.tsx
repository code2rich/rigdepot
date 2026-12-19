// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

import { useState } from 'preact/hooks'
import { api, unwrap, type Schemas } from '../../api/client'
import { t } from '../../i18n'
import { Fail } from '../../ui/fail'
import { Loading, LoadError, useLoad } from '../../ui/load'
import { Modal } from '../../ui/overlay'
import { isStale } from './content'

export function AdoptSourceDialog(props: {
  resource: Schemas['ManagedResource']
  onClose: () => void
  onDone: (resource: Schemas['ManagedResource']) => void
  onStale: () => Promise<void>
}) {
  const sources = useLoad(async () => unwrap(await api.GET('/api/v1/sources')).items)
  const [sourceId, setSourceId] = useState('')
  const [commit, setCommit] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<unknown>(null)
  const source = sources.data?.find((item) => item.id === sourceId)
  const valid = /^[0-9a-f]{40}([0-9a-f]{24})?$/.test(commit.trim())
  const eligible =
    props.resource.status === 'published' && props.resource.origin === 'upload' && !props.resource.has_draft
  const close = () => {
    if (!busy) props.onClose()
  }

  const adopt = async () => {
    if (!source || !valid || !eligible || busy) return
    setBusy(true)
    setError(null)
    try {
      const next = unwrap(
        await api.POST('/api/v1/resources/{code}/adopt-source', {
          params: { path: { code: props.resource.code }, header: { 'If-Match': props.resource.etag } },
          body: { source_id: source.id, source_etag: source.etag, commit: commit.trim() },
        }),
      )
      props.onDone(next)
    } catch (err) {
      setError(err)
      if (isStale(err)) {
        await Promise.all([props.onStale(), sources.reload()])
      }
    } finally {
      setBusy(false)
    }
  }

  return (
    <Modal
      title={t('resources.adopt.title')}
      onClose={close}
      foot={
        <>
          <button type="button" class="btn ghost" disabled={busy} onClick={close}>
            {t('ui.cancel')}
          </button>
          <button
            type="button"
            class="btn primary"
            disabled={busy || !source || !valid || !eligible}
            onClick={() => void adopt()}
          >
            {t('resources.adopt.confirm')}
          </button>
        </>
      }
    >
      <p>{t('resources.adopt.description')}</p>
      {sources.state === 'loading' && <Loading />}
      {sources.state === 'failed' && <LoadError error={sources.error} retry={sources.reload} />}
      {sources.state === 'ready' && (
        <>
          <label class="field">
            <span>{t('resources.adopt.source')}</span>
            <select
              value={sourceId}
              disabled={busy}
              onChange={(e) => {
                setSourceId(e.currentTarget.value)
                setCommit('')
              }}
            >
              <option value="">{t('resources.adopt.select')}</option>
              {sources.data.map((item) => (
                <option key={item.id} value={item.id}>
                  {item.name}
                </option>
              ))}
            </select>
          </label>
          {source && (
            <p class="mono">
              {source.url}
              {source.branch && <> · {source.branch}</>}
              {source.dir && <> · {source.dir}</>}
            </p>
          )}
          <label class="field">
            <span>{t('resources.adopt.commit')}</span>
            <input
              type="text"
              class="mono"
              disabled={busy || !source}
              value={commit}
              onInput={(e) => setCommit(e.currentTarget.value)}
            />
          </label>
        </>
      )}
      <Fail error={error} />
    </Modal>
  )
}
