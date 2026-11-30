// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

// What the console says when the server refuses an environment, a server, a database or an MCP server for
// what it refers to (ENV1-22, internal/server/catalog/envs.go), in the person's language instead of the
// server's English detail:
//
//   - 400 resource.personal_env_not_dev, params {tier, env?}: a personal one (the "me" scope) that is not, or
//     does not belong to, an environment of tier dev. tier is empty when env is not a published environment.
//   - 400 request.invalid whose errors[] have the code undefined-ref: it refers to something that is not
//     published, is itself, or is of the wrong kind. Each such error's detail says which; it is the server's
//     English, so it is shown as it is, after the console's own sentence. Its field says where the resource
//     names the code (env, via, depends[0].env, database …); refusalProblems marks the register form's
//     item for it.

import { ApiError, type Schemas } from '../../api/client'
import { t, type MessageKey } from '../../i18n'
import type { Known } from '../../ui/fail'
import type { Problems } from '../envs/register'
import { TIERS, type Tier } from '../envs/tiers'

/** The reference errors' code, the repository reader's (repoformat.CodeUndefinedRef). */
export const UNDEFINED_REF = 'undefined-ref'

const TIER_NAME: Record<Tier, MessageKey> = {
  dev: 'envs.tier.dev',
  test: 'envs.tier.test',
  staging: 'envs.tier.staging',
  prod: 'envs.tier.prod',
}

/** A message and what goes into it; the tier is still its code, refusalKnown names it. */
export interface Refusal {
  code: string
  key: MessageKey
  params: Record<string, string>
}

const isTier = (s: string): s is Tier => (TIERS as readonly string[]).includes(s)

/** refusal is the message for the refusals this file is about, or undefined for any other failure. */
export function refusal(err: unknown): Refusal | undefined {
  if (!(err instanceof ApiError)) return undefined
  const p: Schemas['Problem'] | undefined = err.problem
  if (err.code === 'resource.personal_env_not_dev') {
    const tier = typeof p?.params?.tier === 'string' ? p.params.tier : ''
    const env = typeof p?.params?.env === 'string' ? p.params.env : ''
    if (!env) return { code: err.code, key: 'resources.error.personal_env', params: { tier } }
    if (!isTier(tier))
      return { code: err.code, key: 'resources.error.personal_env.unpublished', params: { env } }
    return { code: err.code, key: 'resources.error.personal_env.child', params: { env, tier } }
  }
  if (err.code === 'request.invalid') {
    const refs = (p?.errors ?? []).filter((e) => e.code === UNDEFINED_REF)
    if (refs.length === 0) return undefined
    const details = refs.map((e) => e.detail || e.field).filter(Boolean)
    return { code: err.code, key: 'resources.error.undefined_ref', params: { details: details.join('; ') } }
  }
  return undefined
}

/** refusalKnown is <Fail known={…}> for a document the server refused: the console's own sentence. */
export function refusalKnown(err: unknown): Known {
  const r = refusal(err)
  if (!r) return {}
  const params = { ...r.params }
  if (params.tier !== undefined) params.tier = isTier(params.tier) ? t(TIER_NAME[params.tier]) : params.tier
  return { [r.code]: t(r.key, params) }
}

/** The register form's items a reference can be in, by the server's field (FieldError.field). */
const FORM_ITEMS: readonly string[] = ['env', 'via']

/**
 * refusalProblems marks the items of the register form (envs/register-dialog.tsx EnvFields) that hold a
 * reference the server found to nothing published, for problems={…}; empty for any other failure.
 */
export function refusalProblems(err: unknown): Problems {
  if (!(err instanceof ApiError) || err.code !== 'request.invalid') return {}
  const out: Problems = {}
  for (const e of err.problem?.errors ?? []) {
    if (e.code === UNDEFINED_REF && FORM_ITEMS.includes(e.field)) out[e.field] = 'envs.reg.err.unpublished'
  }
  return out
}
