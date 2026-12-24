import type { ReactNode } from 'react'
import { t } from '../i18n'
import { showToast } from '../state/store'
import { ChevronIcon } from './icons'

// The pieces the settings pages are built from: a section title, a card's
// title row, a switch. Each is one rule of settings.css, so the pages read as
// the structure they draw.

/** The title of a section, with a note or a control at its right. */
export function SectionHead({ title, right, meta }: { title: ReactNode; right?: ReactNode; meta?: ReactNode }) {
  return (
    <div className="st-sec-hd">
      <h3>{title}</h3>
      {right !== undefined ? <div className="st-rt">{right}</div> : meta !== undefined ? <span className="st-m">{meta}</span> : null}
    </div>
  )
}

/** What stands at the right end of a title row: a status, a switch, buttons. */
export function LeadRight({ children }: { children: ReactNode }) {
  return <div className="st-vv">{children}</div>
}

/**
 * The title row of a card: an icon, a name with its badge and a line under
 * it, and what can be done there. With `onClick` the whole row is a button
 * that opens what is under it (`open`), and ends in a chevron; without it the
 * row only tells. `plain` draws the icon as it is, without the plate under
 * it: for an icon that is a picture of its own, such as an app's. `end`
 * keeps what can be done there beside the text, at the row's right end,
 * where it otherwise stands under the text.
 */
export function Lead({
  icon,
  title,
  pill,
  desc,
  right,
  onClick,
  open,
  plain,
  end,
}: {
  icon: ReactNode
  title: ReactNode
  pill?: ReactNode
  desc?: ReactNode
  right?: ReactNode
  onClick?: () => void
  open?: boolean
  plain?: boolean
  end?: boolean
}) {
  const text = (
    <div className="st-tx">
      <div className="st-tt">
        <span className="st-nm">{title}</span>
        {pill}
      </div>
      {desc !== undefined && <div className="st-ds">{desc}</div>}
    </div>
  )
  if (!onClick) {
    return (
      <div className={end ? 'st-lead end' : right !== undefined ? 'st-lead' : 'st-lead noact'}>
        <span className={plain ? 'st-ic28 plain' : 'st-ic28'}>{icon}</span>
        {text}
        {right}
      </div>
    )
  }
  return (
    <button type="button" className={end ? 'st-lead tap end' : open ? 'st-lead tap open' : 'st-lead tap'} aria-expanded={!!open} onClick={onClick}>
      <span className={plain ? 'st-ic28 plain' : 'st-ic28'}>{icon}</span>
      {text}
      {right}
      <span className="st-chev">
        <ChevronIcon />
      </span>
    </button>
  )
}

/**
 * A row under a card's title row that belongs to it, such as a device or a
 * subscription. It has no icon of its own: its text starts where the title
 * row's text does, and what can be done with it stands at the right.
 */
export function SubRow({ title, pill, desc, right }: { title: ReactNode; pill?: ReactNode; desc?: ReactNode; right?: ReactNode }) {
  return (
    <div className="st-dev">
      <div className="st-tx">
        <div className="st-tt">
          <span className="st-nm">{title}</span>
          {pill}
        </div>
        {desc !== undefined && <div className="st-ds">{desc}</div>}
      </div>
      {right}
    </div>
  )
}

/** A switch. The label names what it switches for screen readers. */
export function Toggle({ on, label, disabled, onToggle }: { on: boolean; label: string; disabled?: boolean; onToggle: () => void }) {
  return <button type="button" className="st-tgl" role="switch" aria-checked={on} aria-label={label} disabled={disabled} onClick={onToggle} />
}

/** The sentence under a card that says what it is for. */
export function Footnote({ children }: { children: ReactNode }) {
  return <p className="st-fn">{children}</p>
}

/** What came of a test or a copy, said briefly. */
export function reportTest(results: { status: string; error?: string }[], sent: string): boolean {
  const failed = results.find((d) => d.status !== 'ok')
  if (failed) showToast(t('parts.sendFailed', { error: failed.error ?? '' }))
  else showToast(sent)
  return !failed
}
