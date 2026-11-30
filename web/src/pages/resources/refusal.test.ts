// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

import { describe, expect, it } from 'vitest'
import { ApiError, type Schemas } from '../../api/client'
import { UNDEFINED_REF, refusal, refusalKnown, refusalProblems } from './refusal'

// The server's code for a reference to nothing published: the repository reader's, repoformat.CodeUndefinedRef.
const goConfig = Object.values(
  import.meta.glob('../../../../internal/repoformat/config.go', {
    query: '?raw',
    import: 'default',
    eager: true,
  }),
)[0] as string

const problem = (p: Partial<Schemas['Problem']> & { code: string }): ApiError =>
  new ApiError(400, { type: 'about:blank', title: 'Bad Request', status: 400, ...p })

describe('refusal', () => {
  it("knows the server's code for a reference to nothing published", () => {
    expect(goConfig).toMatch(new RegExp(`CodeUndefinedRef\\s*= "${UNDEFINED_REF}"`))
  })

  it('says why a personal environment is refused, with its tier', () => {
    expect(refusal(problem({ code: 'resource.personal_env_not_dev', params: { tier: 'test' } }))).toEqual({
      code: 'resource.personal_env_not_dev',
      key: 'resources.error.personal_env',
      params: { tier: 'test' },
    })
  })

  it('names the environment of a personal server or database', () => {
    expect(
      refusal(problem({ code: 'resource.personal_env_not_dev', params: { tier: 'prod', env: 'shop-prod' } })),
    ).toEqual({
      code: 'resource.personal_env_not_dev',
      key: 'resources.error.personal_env.child',
      params: { env: 'shop-prod', tier: 'prod' },
    })
    // The server sends an empty tier when the environment is not published.
    expect(
      refusal(problem({ code: 'resource.personal_env_not_dev', params: { tier: '', env: 'shop-new' } }))?.key,
    ).toBe('resources.error.personal_env.unpublished')
  })

  it('lists what is not published, from the reference errors only', () => {
    const err = problem({
      code: 'request.invalid',
      errors: [
        {
          field: 'env',
          code: 'undefined-ref',
          detail: 'refers to "shop-x", which is not a published resource',
        },
        { field: 'meta.name', code: 'required' },
        {
          field: 'database',
          code: 'undefined-ref',
          detail: 'database: "shop-y" is not a database but of kind env',
        },
      ],
    })
    expect(refusal(err)).toEqual({
      code: 'request.invalid',
      key: 'resources.error.undefined_ref',
      params: {
        details:
          'refers to "shop-x", which is not a published resource; database: "shop-y" is not a database but of kind env',
      },
    })
  })

  it('leaves every other failure to the general text', () => {
    expect(
      refusal(problem({ code: 'request.invalid', errors: [{ field: 'meta.name', code: 'required' }] })),
    ).toBe(undefined)
    expect(refusal(problem({ code: 'resource.plaintext_secret' }))).toBe(undefined)
    expect(refusal(new Error('boom'))).toBe(undefined)
    expect(refusalKnown(null)).toEqual({})
  })

  it('gives <Fail> a text for exactly the refused code', () => {
    const known = refusalKnown(problem({ code: 'resource.personal_env_not_dev', params: { tier: 'test' } }))
    expect(Object.keys(known)).toEqual(['resource.personal_env_not_dev'])
  })
})

describe('refusalProblems', () => {
  it("marks the register form's items the server points at", () => {
    const err = problem({
      code: 'request.invalid',
      errors: [
        { field: 'via', code: 'undefined-ref', detail: 'refers to itself ("x")' },
        { field: 'depends[0].env', code: 'undefined-ref', detail: 'refers to "y"' },
        { field: 'env', code: 'required' },
      ],
    })
    expect(refusalProblems(err)).toEqual({ via: 'envs.reg.err.unpublished' })
    expect(
      refusalProblems(
        problem({ code: 'request.invalid', errors: [{ field: 'env', code: 'undefined-ref' }] }),
      ),
    ).toEqual({ env: 'envs.reg.err.unpublished' })
    expect(
      refusalProblems(problem({ code: 'resource.personal_env_not_dev', params: { tier: 'test' } })),
    ).toEqual({})
    expect(refusalProblems(null)).toEqual({})
  })
})
