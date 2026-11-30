// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

// Registering an environment, a server or a database (the prototype's envNew dialog). Either into the
// resource repository, which is the recommended way: the dialog writes the file to put at envs/, servers/ or
// databases/<code>.yaml, to commit and merge like any other resource; or on the web only (for addresses that
// should stay out of Git, typically production): it becomes a draft, checked and published in resource
// management. EnvFields, the fields of the three kinds, also serves resource management's "new resource".
// No field takes a password or a key: only the name of a secret, written as a ${secret:NAME} reference.

import type { ComponentChildren } from 'preact'
import { useState } from 'preact/hooks'
import { api, unwrap } from '../../api/client'
import { t, type MessageKey } from '../../i18n'
import { Seg } from '../../ui/controls'
import { Fail } from '../../ui/fail'
import { Field, FieldShell, describedBy } from '../../ui/field'
import { Icon } from '../../ui/icons'
import { useLoad } from '../../ui/load'
import { Modal } from '../../ui/overlay'
import { kindName } from '../../ui/resource'
import { CodeBox, copy } from '../../ui/say'
import { toast } from '../../ui/toast'
import { putDocument } from '../resources/content'
import { refusalKnown, refusalProblems } from '../resources/refusal'
import { ENGINE, LEVEL, LOGIN, TIER } from './parts'
import {
  GATED_ENGINES,
  REG_KINDS,
  blankForm,
  fileOf,
  levels,
  problems,
  ref,
  repoPath,
  request,
  type Form,
  type LevelChoice,
  type Problems,
  type RegKind,
} from './register'
import { TIERS, type EnvMap, type Tier } from './tiers'
import { toYaml } from './yaml'

/** What the fields need to offer choices: the person's map (environments, bastions) and their secrets. */
export interface EnvContext {
  map?: EnvMap
  secrets: string[]
}

/** useEnvContext loads the map and the secret names; either failing only leaves its choices out. */
export function useEnvContext(map?: EnvMap): EnvContext {
  const loaded = useLoad(async () => {
    const [m, s] = await Promise.all([
      map ? Promise.resolve(map) : api.GET('/api/v1/me/envmap').then(unwrap, () => undefined),
      api.GET('/api/v1/me/secrets').then(
        (res) => res.data?.items.map((x) => x.name) ?? [],
        () => [],
      ),
    ])
    return { map: m, secrets: s }
  }, [map])
  return loaded.data ?? { map, secrets: [] }
}

/** envTier is the tier of the environment a server or database belongs to, when the map has it. */
export function envTier(ctx: EnvContext, f: Form): Tier | undefined {
  return ctx.map?.envs.find((e) => e.code === f.env)?.tier
}

const NEW = '\u0000new'

/** SecretPick chooses the secret holding a password or key: a known one, a new name, or none. */
function SecretPick(props: {
  id: string
  label: string
  value: string
  names: readonly string[]
  error?: MessageKey
  onChange: (name: string) => void
}) {
  const [typing, setTyping] = useState(props.value !== '' && !props.names.includes(props.value))
  const error = props.error && t(props.error)
  return (
    <FieldShell id={props.id} label={props.label} error={error}>
      <select
        class="field mono"
        id={props.id}
        value={typing ? NEW : props.value}
        aria-invalid={error ? true : undefined}
        aria-describedby={describedBy(props.id, undefined, error)}
        onChange={(e) => {
          const v = e.currentTarget.value
          setTyping(v === NEW)
          props.onChange(v === NEW ? '' : v)
        }}
      >
        <option value="">{t('envs.reg.secret.none')}</option>
        {props.names.map((n) => (
          <option key={n} value={n}>
            {ref(n)}
          </option>
        ))}
        <option value={NEW}>{t('envs.reg.secret.new')}</option>
      </select>
      {typing && (
        <input
          class="field mono ev-mt"
          aria-label={t('envs.reg.secret.name', { field: props.label })}
          placeholder="MEMBER_TEST_DB_RO"
          maxLength={64}
          autocomplete="off"
          spellcheck={false}
          value={props.value}
          onInput={(e) => props.onChange(e.currentTarget.value.trim().toUpperCase())}
        />
      )}
    </FieldShell>
  )
}

/** Row is a line of several fields, side by side when there is room. */
function Row(props: { children: ComponentChildren }) {
  return <div class="grid g2 ev-row">{props.children}</div>
}

/** EnvFields are the fields of an environment, a server or a database, apart from the name and code. */
export function EnvFields(props: {
  form: Form
  onChange: (f: Form) => void
  ctx: EnvContext
  problems: Problems
  idPrefix?: string
}) {
  const f = props.form
  const id = (s: string) => `${props.idPrefix ?? 'er'}-${s}`
  const p = (field: string) => {
    const k = props.problems[field]
    return k ? t(k) : undefined
  }
  const set = (patch: Partial<Form>) => props.onChange(keepLevel({ ...f, ...patch }, props.ctx))
  const envs = props.ctx.map?.envs ?? []

  if (f.kind === 'env') {
    return (
      <>
        <div>
          <div class="fl">{t('envs.reg.tier')}</div>
          <Seg
            value={f.tier}
            onChange={(tier) => set({ tier })}
            label={t('envs.reg.tier')}
            items={TIERS.map((tier) => [tier, t(TIER[tier][0])] as const)}
          />
          <p class="hint">
            {t(TIER[f.tier][2])} · {t(TIER[f.tier][3])}
          </p>
        </div>
        <div>
          <div class="fl">{t('envs.reg.urls')}</div>
          {f.urls.map((u, i) => (
            <div key={i} class="ev-line">
              <Field
                id={id(`un${i}`)}
                label={t('envs.reg.url.name')}
                value={u.name}
                error={p(`urls.${i}.name`)}
                placeholder={t('envs.reg.url.name_ph')}
                onInput={(e) =>
                  set({ urls: f.urls.map((x, j) => (j === i ? { ...x, name: e.currentTarget.value } : x)) })
                }
              />
              <Field
                id={id(`uu${i}`)}
                label={t('envs.reg.url.url')}
                mono
                value={u.url}
                error={p(`urls.${i}.url`)}
                placeholder="https://member-test.example.com/admin"
                onInput={(e) =>
                  set({ urls: f.urls.map((x, j) => (j === i ? { ...x, url: e.currentTarget.value } : x)) })
                }
              />
              <RemoveButton onClick={() => set({ urls: f.urls.filter((_, j) => j !== i) })} />
            </div>
          ))}
          <button
            type="button"
            class="btn sm"
            onClick={() => set({ urls: [...f.urls, { name: '', url: '' }] })}
          >
            <Icon name="plus" />
            {t('envs.reg.add_url')}
          </button>
        </div>
        <div>
          <div class="fl">
            {t('envs.reg.accounts')} <span class="faint">{t('envs.reg.accounts.note')}</span>
          </div>
          {f.accounts.map((a, i) => (
            <div key={i} class="ev-line acct">
              <Field
                id={id(`an${i}`)}
                label={t('envs.reg.account.name')}
                value={a.name}
                error={p(`accounts.${i}.name`)}
                placeholder={t('envs.reg.account.name_ph')}
                onInput={(e) =>
                  set({
                    accounts: f.accounts.map((x, j) => (j === i ? { ...x, name: e.currentTarget.value } : x)),
                  })
                }
              />
              <Field
                id={id(`au${i}`)}
                label={t('envs.reg.account.user')}
                mono
                autocomplete="off"
                value={a.user}
                error={p(`accounts.${i}.user`)}
                onInput={(e) =>
                  set({
                    accounts: f.accounts.map((x, j) => (j === i ? { ...x, user: e.currentTarget.value } : x)),
                  })
                }
              />
              <SecretPick
                id={id(`as${i}`)}
                label={t('envs.reg.account.secret')}
                value={a.secret}
                names={props.ctx.secrets}
                error={props.problems[`accounts.${i}.secret`]}
                onChange={(secret) =>
                  set({ accounts: f.accounts.map((x, j) => (j === i ? { ...x, secret } : x)) })
                }
              />
              <RemoveButton onClick={() => set({ accounts: f.accounts.filter((_, j) => j !== i) })} />
            </div>
          ))}
          <button
            type="button"
            class="btn sm"
            onClick={() => set({ accounts: [...f.accounts, { name: '', user: '', secret: '' }] })}
          >
            <Icon name="plus" />
            {t('envs.reg.add_account')}
          </button>
        </div>
        <FieldShell id={id('rules')} label={t('envs.reg.rules')} note={t('envs.reg.rules.note')}>
          <textarea
            class="field"
            id={id('rules')}
            rows={3}
            value={f.rules}
            placeholder={t('envs.reg.rules.ph')}
            onInput={(e) => set({ rules: e.currentTarget.value })}
          />
        </FieldShell>
      </>
    )
  }

  const tier = envTier(props.ctx, f)
  const bastions = (props.ctx.map?.servers ?? []).filter((s) => s.env === f.env && s.code !== f.code)
  const allowed = levels(f.kind, tier, f.engine)
  const levelHint: MessageKey =
    f.kind === 'database' && !GATED_ENGINES.includes(f.engine)
      ? 'envs.reg.level.engine'
      : tier === 'prod'
        ? 'envs.reg.level.prod'
        : tier === 'staging'
          ? 'envs.reg.level.staging'
          : 'envs.reg.level.hint'
  const common = (
    <Row>
      <FieldShell id={id('env')} label={t('envs.reg.env')} error={p('env')}>
        {envs.length > 0 ? (
          <select
            class="field"
            id={id('env')}
            value={f.env}
            onChange={(e) => set({ env: e.currentTarget.value, via: '' })}
          >
            {!envs.some((e) => e.code === f.env) && <option value={f.env}>{f.env || '—'}</option>}
            {envs.map((e) => (
              <option key={e.code} value={e.code}>
                {e.name} · {t(TIER[e.tier][0])}
              </option>
            ))}
          </select>
        ) : (
          <input
            class="field mono"
            id={id('env')}
            value={f.env}
            placeholder="shop-test"
            onInput={(e) => set({ env: e.currentTarget.value.trim().toLowerCase() })}
          />
        )}
      </FieldShell>
      <Field
        id={id('host')}
        label={t('envs.reg.host')}
        mono
        value={f.host}
        error={p('host')}
        placeholder={f.kind === 'server' ? 'app01.member-test.example.com' : 'mysql.member-test.example.com'}
        onInput={(e) => set({ host: e.currentTarget.value })}
      />
    </Row>
  )
  const via = (
    <FieldShell id={id('via')} label={t('envs.reg.via')} error={p('via')}>
      <select
        class="field"
        id={id('via')}
        value={f.via}
        onChange={(e) => set({ via: e.currentTarget.value })}
      >
        <option value="">{t('envs.reg.via.none')}</option>
        {bastions.map((s) => (
          <option key={s.code} value={s.code}>
            {s.name} · {s.code}
          </option>
        ))}
      </select>
    </FieldShell>
  )
  const level = (
    <div>
      <div class="fl">{t('envs.reg.level')}</div>
      <Seg<LevelChoice>
        value={f.level}
        onChange={(level) => set({ level })}
        label={t('envs.reg.level')}
        items={[['', t('envs.level.default')] as const, ...allowed.map((l) => [l, t(LEVEL[l][0])] as const)]}
      />
      <p class="hint" role={p('level') ? 'alert' : undefined}>
        {p('level') ?? t(levelHint)}
      </p>
    </div>
  )

  if (f.kind === 'server') {
    return (
      <>
        {common}
        <Row>
          <Field
            id={id('role')}
            label={t('envs.reg.role')}
            value={f.role}
            placeholder={t('envs.reg.role.ph')}
            onInput={(e) => set({ role: e.currentTarget.value })}
          />
          {via}
        </Row>
        <Row>
          <FieldShell id={id('method')} label={t('envs.reg.method')}>
            <select
              class="field"
              id={id('method')}
              value={f.method}
              onChange={(e) => set({ method: e.currentTarget.value as Form['method'] })}
            >
              {(Object.keys(LOGIN) as Form['method'][]).map((m) => (
                <option key={m} value={m}>
                  {t(LOGIN[m] ?? 'envs.login.none')}
                </option>
              ))}
            </select>
          </FieldShell>
          {f.method !== 'none' && (
            <Field
              id={id('user')}
              label={t('envs.reg.user')}
              mono
              autocomplete="off"
              value={f.user}
              placeholder="deploy"
              onInput={(e) => set({ user: e.currentTarget.value })}
            />
          )}
        </Row>
        {f.method !== 'none' && (
          <SecretPick
            id={id('secret')}
            label={t(f.method === 'password' ? 'envs.reg.secret.password' : 'envs.reg.secret.key')}
            value={f.secret}
            names={props.ctx.secrets}
            error={props.problems.secret}
            onChange={(secret) => set({ secret })}
          />
        )}
        {level}
      </>
    )
  }

  return (
    <>
      <Row>
        <FieldShell id={id('engine')} label={t('envs.reg.engine')}>
          <select
            class="field"
            id={id('engine')}
            value={f.engine}
            onChange={(e) => set({ engine: e.currentTarget.value as Form['engine'] })}
          >
            {(['mysql', 'postgres', 'sqlite', 'redis', 'mongodb', 'other'] as const).map((g) => {
              const name = ENGINE[g] ?? t('envs.engine.other')
              return (
                <option key={g} value={g}>
                  {GATED_ENGINES.includes(g) ? name : t('envs.reg.engine.described', { engine: name })}
                </option>
              )
            })}
          </select>
        </FieldShell>
        <Field
          id={id('version')}
          label={t('envs.reg.version')}
          mono
          value={f.version}
          placeholder="8.0"
          onInput={(e) => set({ version: e.currentTarget.value })}
        />
      </Row>
      {common}
      <Row>
        <Field
          id={id('port')}
          label={t('envs.reg.port')}
          mono
          inputMode="numeric"
          value={f.port}
          error={p('port')}
          placeholder="3306"
          onInput={(e) => set({ port: e.currentTarget.value })}
        />
        <Field
          id={id('db')}
          label={t('envs.reg.database')}
          mono
          value={f.database}
          placeholder="member"
          onInput={(e) => set({ database: e.currentTarget.value })}
        />
      </Row>
      {via}
      <Row>
        <Field
          id={id('ru')}
          label={t('envs.reg.read_user')}
          mono
          autocomplete="off"
          value={f.readUser}
          placeholder="ai_ro"
          onInput={(e) => set({ readUser: e.currentTarget.value })}
        />
        <SecretPick
          id={id('rs')}
          label={t('envs.reg.read_secret')}
          value={f.readSecret}
          names={props.ctx.secrets}
          error={props.problems.readSecret}
          onChange={(readSecret) => set({ readSecret })}
        />
      </Row>
      {level}
    </>
  )
}

/** keepLevel drops a chosen level the environment's tier or the engine no longer allows. */
function keepLevel(f: Form, ctx: EnvContext): Form {
  if (f.kind === 'env' || !f.level) return f
  return levels(f.kind, envTier(ctx, f), f.engine).includes(f.level) ? f : { ...f, level: '' }
}

function RemoveButton(props: { onClick: () => void }) {
  return (
    <button
      type="button"
      class="btn ghost icon ev-rm"
      onClick={props.onClick}
      aria-label={t('envs.reg.remove')}
      title={t('envs.reg.remove')}
    >
      <Icon name="x" />
    </button>
  )
}

/** The scopes to choose from: the organisation and the products, from the server or else from the map. */
function useScopes(map: EnvMap): [string, string][] {
  const products = useLoad(async () => unwrap(await api.GET('/api/v1/products')).items, [])
  const list: [string, string][] = [['org', t('resources.scope.org')]]
  if (products.data) for (const p of products.data) list.push([p.code, p.name])
  else for (const code of new Set(map.envs.map((e) => e.scope))) if (code !== 'org') list.push([code, code])
  return list
}

type Dest = 'repo' | 'web'

const NAME_PH: Record<RegKind, MessageKey> = {
  env: 'envs.reg.name.ph.env',
  server: 'envs.reg.name.ph.server',
  database: 'envs.reg.name.ph.database',
}

export function Register(props: { map: EnvMap; onClose: () => void; onRegistered: (code: string) => void }) {
  const ctx = useEnvContext(props.map)
  const scopes = useScopes(props.map)
  const firstScope = props.map.envs.find((e) => e.scope !== 'org')?.scope ?? 'org'
  const [form, setForm] = useState<Form>(() => blankForm('env', firstScope))
  const [dest, setDest] = useState<Dest>('repo')
  const [tried, setTried] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<unknown>(null)

  const wrong = problems(form, envTier(ctx, form))
  const shown: Problems = tried ? wrong : {}
  const ok = Object.keys(wrong).length === 0
  const path = repoPath(form.kind, form.code)
  const file = toYaml(fileOf(form))

  const setKind = (kind: RegKind) => {
    const env = form.env || props.map.envs[0]?.code || ''
    setForm({ ...blankForm(kind, form.scope, env), name: form.name, code: form.code, summary: form.summary })
  }

  const submit = async () => {
    setTried(true)
    if (!ok) return
    if (dest === 'repo') {
      copy(file)
      return
    }
    setBusy(true)
    setError(null)
    const out = await putDocument(form.code, request(form)).catch((err: unknown) => err)
    setBusy(false)
    if (out instanceof Error) {
      setError(out)
      return
    }
    toast(t('envs.reg.done'))
    props.onRegistered(form.code)
  }

  return (
    <Modal
      title={t('envs.reg.title')}
      onClose={props.onClose}
      wide
      foot={
        <>
          <button type="button" class="btn ghost" onClick={props.onClose}>
            {t('ui.cancel')}
          </button>
          <button type="button" class="btn primary" disabled={busy} onClick={() => void submit()}>
            {dest === 'repo' ? t('envs.reg.submit.repo') : t('envs.reg.submit.web')}
          </button>
        </>
      }
    >
      <div>
        <div class="fl">{t('envs.reg.kind')}</div>
        <Seg
          value={form.kind}
          onChange={setKind}
          label={t('envs.reg.kind')}
          items={REG_KINDS.map((k) => [k, kindName(k)] as const)}
        />
      </div>
      <div>
        <div class="fl">{t('envs.reg.dest')}</div>
        <Seg
          value={dest}
          onChange={setDest}
          label={t('envs.reg.dest')}
          items={[
            ['repo', t('envs.reg.dest.repo')],
            ['web', t('envs.reg.dest.web')],
          ]}
        />
        <p class="hint">
          {dest === 'repo' ? t('envs.reg.dest.repo.hint', { path }) : t('envs.reg.dest.web.hint')}
        </p>
      </div>
      <Row>
        <Field
          id="er-name"
          label={t('envs.reg.name')}
          value={form.name}
          maxLength={64}
          error={shown.name && t(shown.name)}
          placeholder={t(NAME_PH[form.kind])}
          onInput={(e) => setForm({ ...form, name: e.currentTarget.value })}
        />
        <Field
          id="er-code"
          label={t('envs.reg.code')}
          mono
          maxLength={48}
          value={form.code}
          error={shown.code && t(shown.code)}
          hint={shown.code ? undefined : t('envs.reg.code.hint')}
          placeholder={
            form.kind === 'env'
              ? 'member-test'
              : form.kind === 'server'
                ? 'member-test-app01'
                : 'member-test-mysql'
          }
          onInput={(e) => setForm({ ...form, code: e.currentTarget.value.trim().toLowerCase() })}
        />
      </Row>
      <Row>
        <Field
          id="er-sum"
          label={t('envs.reg.summary')}
          value={form.summary}
          maxLength={200}
          onInput={(e) => setForm({ ...form, summary: e.currentTarget.value })}
        />
        <FieldShell id="er-scope" label={t('envs.reg.scope')}>
          <select
            class="field"
            id="er-scope"
            value={form.scope}
            onChange={(e) => setForm({ ...form, scope: e.currentTarget.value })}
          >
            {scopes.map(([code, name]) => (
              <option key={code} value={code}>
                {name}
              </option>
            ))}
          </select>
        </FieldShell>
      </Row>
      <EnvFields
        form={form}
        onChange={setForm}
        ctx={ctx}
        problems={{ ...shown, ...refusalProblems(error) }}
      />
      <div class="callout info">
        <span class="t13">{t('envs.reg.callout')}</span>
      </div>
      {dest === 'repo' && <CodeBox text={file} label={path} />}
      {tried && !ok && (
        <p class="hint err" role="alert">
          {t('envs.reg.fix')}
        </p>
      )}
      <Fail error={error} known={refusalKnown(error)} />
    </Modal>
  )
}
