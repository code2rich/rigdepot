// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

// A resource's file as it is written in the resource repository (envs/<code>.yaml and the like), from its
// parsed document: for the details drawer's "repository file" and for registering through the repository.
// Only what JSON can hold, in block style, keys in the order given; text that YAML could read as something
// else (a number, true, a key, a ${secret:NAME} reference) is quoted.

type Value = unknown

const reserved = /^(true|false|yes|no|on|off|null|~|y|n)$/i
const numeric = /^[-+]?(\.?[0-9][0-9_]*(\.[0-9_]*)?([eE][-+]?[0-9]+)?|0x[0-9a-fA-F]+|0o[0-7]+|\.inf|\.nan)$/i

/** scalar writes a string, number or boolean; flow says it sits inside [ ], where commas and brackets count. */
export function scalar(v: Value, flow = false): string {
  if (typeof v === 'number' || typeof v === 'boolean') return String(v)
  if (v === null || v === undefined) return 'null'
  const s = typeof v === 'string' ? v : JSON.stringify(v)
  const plain =
    s !== '' &&
    s.trim() === s &&
    !/[\n\r\t]/.test(s) &&
    !/^[-?:,[\]{}#&*!|>'"%@`]/.test(s) &&
    !s.includes(': ') &&
    !s.includes(' #') &&
    !s.endsWith(':') &&
    !s.includes('${') &&
    !(flow && /[,[\]{}]/.test(s)) &&
    !reserved.test(s) &&
    !numeric.test(s)
  return plain ? s : JSON.stringify(s)
}

const isObject = (v: Value): v is Record<string, Value> =>
  typeof v === 'object' && v !== null && !Array.isArray(v)

/** A list of words (stages, commands) is written on one line; a list of sentences one item a line. */
const isWord = (v: Value) => typeof v === 'number' || (typeof v === 'string' && /^[A-Za-z0-9._+-]+$/.test(v))

function lines(obj: Record<string, Value>, indent: string, out: string[]) {
  for (const [key, v] of Object.entries(obj)) {
    if (v === undefined) continue
    const k = scalar(key)
    if (Array.isArray(v)) {
      if (v.length === 0) out.push(`${indent}${k}: []`)
      else if (v.every(isWord)) out.push(`${indent}${k}: [${v.map((x) => scalar(x, true)).join(', ')}]`)
      else {
        out.push(`${indent}${k}:`)
        for (const item of v) item_(item, `${indent}  `, out)
      }
    } else if (isObject(v)) {
      if (Object.keys(v).length === 0) out.push(`${indent}${k}: {}`)
      else {
        out.push(`${indent}${k}:`)
        lines(v, `${indent}  `, out)
      }
    } else {
      out.push(`${indent}${k}: ${scalar(v)}`)
    }
  }
}

function item_(v: Value, indent: string, out: string[]) {
  if (isObject(v) && Object.keys(v).length > 0) {
    const inner: string[] = []
    lines(v, `${indent}  `, inner)
    const [first = '', ...rest] = inner
    out.push(`${indent}- ${first.slice(indent.length + 2)}`, ...rest)
  } else if (Array.isArray(v)) {
    out.push(`${indent}- [${v.map((x) => scalar(x, true)).join(', ')}]`)
  } else {
    out.push(`${indent}- ${isObject(v) ? '{}' : scalar(v)}`)
  }
}

/**
 * toYaml writes a document. A blank line sets each top-level block of several lines apart from what is
 * around it, as the repository's examples do; one-line keys stay together.
 */
export function toYaml(doc: Record<string, Value>): string {
  let text = ''
  let prevMulti = false
  for (const [key, v] of Object.entries(doc)) {
    if (v === undefined) continue
    const out: string[] = []
    lines({ [key]: v }, '', out)
    const multi = out.length > 1
    if (text !== '') text += multi || prevMulti ? '\n\n' : '\n'
    text += out.join('\n')
    prevMulti = multi
  }
  return `${text}\n`
}
