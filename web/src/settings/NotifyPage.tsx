import { useEffect, useState } from 'react'
import { t, useLocale } from '../i18n'
import { copyText } from '../lib/clipboard'
import { refreshRecent, showToast, useStore } from '../state/store'
import { BarkSection } from './BarkSection'
import { DndSection } from './DndSection'
import { CodeIcon } from './icons'
import { howToNotify, notifyBanner } from './notify'
import { NotifyApps } from './NotifyApps'
import { Lead, SectionHead } from './parts'
import { PushSection } from './PushSection'
import './notify-page.css'

/**
 * 设置 › 通知: a reminder at the top while something is wrong, then the ways
 * of pushing (Web Push, and Bark next to it), 免打扰, the apps, and how
 * anything sends a notification.
 */
export function NotifyPage() {
  const recent = useStore((s) => s.recent)
  const now = useNow()
  const banner = notifyBanner(recent?.outlet)

  // The reminder is about the last delivery. The store reads the recent
  // notifications after boot and while the bell is open, so they are read
  // again when this page opens.
  useEffect(() => {
    void refreshRecent()
  }, [])

  return (
    <>
      {banner && (
        <div className="st-banner" role="status">
          <span className={`st-dot ${banner.tone}`} />
          <div className="st-tx">
            <div className="st-tt">
              <span className="st-nm">{banner.title}</span>
            </div>
            {banner.detail && <div className="st-ds">{banner.detail}</div>}
          </div>
        </div>
      )}
      <section className="st-sec">
        <SectionHead title={t('notifyPage.methods')} />
        <div className="st-stack">
          <div>
            <PushSection />
          </div>
          <div>
            <BarkSection now={now} />
          </div>
        </div>
      </section>
      <DndSection now={now} />
      <NotifyApps now={now} />
      <HowTo />
    </>
  )
}

/** The moment of now, read again at every turn of a minute: a window that ends, a mute that runs out. */
function useNow(): number {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    let timer: ReturnType<typeof setTimeout>
    const atNextMinute = (): void => {
      timer = setTimeout(
        () => {
          setNow(Date.now())
          atNextMinute()
        },
        60_000 - (Date.now() % 60_000) + 50,
      )
    }
    atNextMinute()
    return () => clearTimeout(timer)
  }, [])
  return now
}

/** 接入方式: the one route everything sends a notification with, folded up under its title row. */
function HowTo() {
  useLocale()
  const [open, setOpen] = useState(false)
  const text = howToNotify(window.location.origin)
  const copy = (): void => {
    void copyText(text.command).then((ok) => showToast(ok ? t('common.copied') : t('common.copyFailedRetry')))
  }

  return (
    <section className="st-sec">
      <SectionHead title={t('notifyPage.howTo')} />
      <div className="st-card">
        <Lead icon={<CodeIcon />} title={t('notifyPage.howTo')} desc={t('notifyPage.howToDesc')} onClick={() => setOpen((v) => !v)} open={open} />
        {open && (
          <div className="st-sub nv-how">
            <div className="st-ds">{t('notifyPage.keyHint')}</div>
            <pre className="st-code block">{text.command}</pre>
            <div className="st-ctl">
              <button type="button" className="btn sm" onClick={copy}>
                {t('notifyPage.copyCmd')}
              </button>
            </div>
            <div className="st-ds">
              {text.barkNote.before}
              <code className="st-code">{text.barkNote.server}</code>
              {text.barkNote.after}
            </div>
          </div>
        )}
      </div>
    </section>
  )
}
