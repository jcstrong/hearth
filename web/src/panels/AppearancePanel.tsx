import { useEffect, useRef, useState, type ReactNode } from 'react'
import { t, useLocale } from '../i18n'
import { api } from '../lib/api'
import type { HerrError, PaletteInfo, ThemePatch } from '../lib/types'
import { setTheme, toHerr, useStore } from '../state/store'
import { BAND_ROWS_OPTIONS, CARDS, FLOWS, ICONS, MODES, nightHint } from '../settings/look'
import { parseIntInRange } from './format'

const RADIUS = { min: 8, max: 32, presets: [12, 20, 28] }
const GAP = { min: 8, max: 24, presets: [12, 16, 20] }
const DEBOUNCE_MS = 300

/**
 * The appearance page: every theme parameter. A change is sent at once and
 * the theme that comes back (tokens included) is shown; numbers are sent
 * 300 ms after typing stops. A refusal is shown with its fix_hint.
 */
export function AppearancePanel() {
  useLocale()
  const theme = useStore((s) => s.theme)
  const [error, setError] = useState<HerrError | null>(null)

  if (!theme) return <p className="pn-note">{t('common.loading')}</p>
  const p = theme.params
  const schemes = theme.palettes.filter((x) => x.kind === 'scheme')
  const neutrals = theme.palettes.filter((x) => x.kind === 'neutral')

  const send = async (patch: ThemePatch) => {
    try {
      const res = await api.setTheme(patch)
      setTheme(res.result)
      setError(null)
    } catch (e) {
      setError(toHerr(e))
    }
  }

  return (
    <div className="pn-form">
      <Field label={t('appearance.mode')}>
        <Seg label={t('appearance.mode')} value={p.mode} options={MODES} onPick={(mode) => void send({ mode })} />
        <p className="st-note">{nightHint()}</p>
      </Field>
      <Field label={t('appearance.scheme')}>
        <Swatches
          label={t('appearance.scheme')}
          value={p.scheme}
          options={schemes.map((x) => ({ value: x.id, label: x.name, info: x }))}
          onPick={(scheme) => void send({ scheme })}
        />
      </Field>
      <Field label={t('appearance.neutral')}>
        <Swatches
          label={t('appearance.neutral')}
          value={p.neutral}
          options={[
            { value: 'auto', label: t('appearance.neutralAuto') },
            ...neutrals.map((x) => ({ value: x.id, label: x.name, info: x })),
          ]}
          onPick={(neutral) => void send({ neutral })}
        />
      </Field>
      <Field label={t('appearance.card')}>
        <Seg label={t('appearance.card')} value={p.card} options={CARDS} onPick={(card) => void send({ card })} />
      </Field>
      <Field label={t('appearance.radius')}>
        <div className="pn-row">
          <Seg
            label={t('appearance.radius')}
            value={String(p.radius)}
            options={RADIUS.presets.map((n) => ({ value: String(n), label: String(n) }))}
            onPick={(v) => void send({ radius: Number(v) })}
          />
          <NumberField label={t('appearance.radiusPx')} value={p.radius} min={RADIUS.min} max={RADIUS.max} onCommit={(radius) => void send({ radius })} />
        </div>
      </Field>
      <Field label={t('appearance.gap')}>
        <div className="pn-row">
          <Seg
            label={t('appearance.gap')}
            value={String(p.gap)}
            options={GAP.presets.map((n) => ({ value: String(n), label: String(n) }))}
            onPick={(v) => void send({ gap: Number(v) })}
          />
          <NumberField label={t('appearance.gapPx')} value={p.gap} min={GAP.min} max={GAP.max} onCommit={(gap) => void send({ gap })} />
        </div>
      </Field>
      <Field label={t('appearance.icons')}>
        <Seg label={t('appearance.iconStyle')} value={p.icons} options={ICONS} onPick={(icons) => void send({ icons })} />
      </Field>
      <Field label={t('appearance.flow')}>
        <Seg label={t('appearance.flow')} value={p.flow} options={FLOWS} onPick={(flow) => void send({ flow })} />
      </Field>
      {p.flow === 'horizontal' && (
        <Field label={t('appearance.bandRows')}>
          <Seg
            label={t('appearance.bandRows')}
            value={String(p.band_rows ?? 0)}
            options={BAND_ROWS_OPTIONS.map((o) => ({ value: String(o.value), label: o.label }))}
            onPick={(v) => void send({ band_rows: Number(v) })}
          />
        </Field>
      )}
      {error && (
        <div className="pn-error" role="alert">
          <b>{error.message}</b>
          {error.fix_hint && <span>{error.fix_hint}</span>}
        </div>
      )}
    </div>
  )
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="pn-field">
      <div className="pn-label">{label}</div>
      {children}
    </div>
  )
}

interface Option<T extends string> {
  value: T
  label: string
}

/** A row of exclusive buttons. */
function Seg<T extends string>({
  label,
  value,
  options,
  onPick,
}: {
  label: string
  value: T
  options: Option<T>[]
  onPick: (v: T) => void
}) {
  return (
    <div className="pn-seg" role="radiogroup" aria-label={label}>
      {options.map((o) => (
        <button key={o.value} type="button" role="radio" aria-checked={o.value === value} onClick={() => onPick(o.value)}>
          {o.label}
        </button>
      ))}
    </div>
  )
}

/** Palette choices with their light / dark swatch; an option without `info` has no swatch. */
function Swatches({
  label,
  value,
  options,
  onPick,
}: {
  label: string
  value: string
  options: (Option<string> & { info?: PaletteInfo })[]
  onPick: (v: string) => void
}) {
  return (
    <div className="pn-sw" role="radiogroup" aria-label={label}>
      {options.map((o) => (
        <button key={o.value} type="button" role="radio" aria-checked={o.value === value} onClick={() => onPick(o.value)}>
          <i aria-hidden="true">
            {o.info ? (
              <>
                <b style={{ background: o.info.swatch.light }} />
                <b style={{ background: o.info.swatch.dark }} />
              </>
            ) : (
              <b className="pn-auto" />
            )}
          </i>
          {o.label}
        </button>
      ))}
    </div>
  )
}

/**
 * An integer input inside [min, max]. While typing, the value is sent after
 * DEBOUNCE_MS without a keystroke; Enter and leaving the field send it at
 * once. Out-of-range text is not sent and is flagged.
 */
function NumberField({
  label,
  value,
  min,
  max,
  onCommit,
}: {
  label: string
  value: number
  min: number
  max: number
  onCommit: (n: number) => void
}) {
  const [typed, setTyped] = useState<string | null>(null)
  const timer = useRef(0)
  useEffect(() => () => window.clearTimeout(timer.current), [])

  const commit = (text: string) => {
    window.clearTimeout(timer.current)
    const n = parseIntInRange(text, min, max)
    if (n !== null && n !== value) onCommit(n)
  }
  const invalid = typed !== null && typed.trim() !== '' && parseIntInRange(typed, min, max) === null

  return (
    <label className="pn-num">
      <input
        type="number"
        inputMode="numeric"
        aria-label={label}
        aria-invalid={invalid || undefined}
        min={min}
        max={max}
        step={1}
        value={typed ?? String(value)}
        onChange={(e) => {
          const text = e.target.value
          setTyped(text)
          window.clearTimeout(timer.current)
          timer.current = window.setTimeout(() => commit(text), DEBOUNCE_MS)
        }}
        onKeyDown={(e) => {
          if (e.key === 'Enter' && typed !== null) commit(typed)
        }}
        onBlur={() => {
          if (typed !== null) commit(typed)
          setTyped(null)
        }}
      />
      <span className={invalid ? 'pn-range bad' : 'pn-range'}>
        {min}–{max}
      </span>
    </label>
  )
}
