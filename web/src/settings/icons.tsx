import type { ReactNode } from 'react'

// Line icons of the settings pages, drawn as in the settings sample.

function Svg({ children }: { children: ReactNode }) {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={1.8} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      {children}
    </svg>
  )
}

export const GearIcon = (): ReactNode => (
  <Svg>
    <circle cx="12" cy="12" r="3" />
    <path d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z" />
  </Svg>
)
export const BellIcon = (): ReactNode => (
  <Svg>
    <path d="M6 16V11a6 6 0 1 1 12 0v5l1.5 2h-15z" />
    <path d="M10 20.5a2 2 0 0 0 4 0" />
  </Svg>
)
export const GlobeIcon = (): ReactNode => (
  <Svg>
    <circle cx="12" cy="12" r="8.5" />
    <path d="M3.5 12h17" />
    <path d="M12 3.5c2.3 2.3 3.5 5.2 3.5 8.5s-1.2 6.2-3.5 8.5c-2.3-2.3-3.5-5.2-3.5-8.5S9.7 5.8 12 3.5z" />
  </Svg>
)
export const PulseIcon = (): ReactNode => (
  <Svg>
    <path d="M3 12h4l2.5-6.5 4.5 13 2.5-6.5H21" />
  </Svg>
)
export const MoonIcon = (): ReactNode => (
  <Svg>
    <path d="M20 14.6A8.6 8.6 0 0 1 9.4 4a8.6 8.6 0 1 0 10.6 10.6z" />
  </Svg>
)
export const CodeIcon = (): ReactNode => (
  <Svg>
    <path d="m8.5 7.5-4.5 4.5 4.5 4.5" />
    <path d="m15.5 7.5 4.5 4.5-4.5 4.5" />
  </Svg>
)
export const WarnIcon = (): ReactNode => (
  <Svg>
    <circle cx="12" cy="12" r="8.5" />
    <path d="M12 7.8v5" />
    <path d="M12 16.3h.01" />
  </Svg>
)
export const InfoIcon = (): ReactNode => (
  <Svg>
    <circle cx="12" cy="12" r="8.5" />
    <path d="M12 11v5M12 7.8h.01" />
  </Svg>
)
export const SlidersIcon = (): ReactNode => (
  <Svg>
    <path d="M6 4v6.5M6 15.5V20M12 4v2.5M12 11.5V20M18 4v9.5M18 18.5V20" />
    <circle cx="6" cy="13" r="2" />
    <circle cx="12" cy="9" r="2" />
    <circle cx="18" cy="16" r="2" />
  </Svg>
)
export const ChevronIcon = (): ReactNode => (
  <Svg>
    <path d="m9.5 6 6 6-6 6" />
  </Svg>
)
export const BackIcon = (): ReactNode => (
  <Svg>
    <path d="m14.5 6-6 6 6 6" />
  </Svg>
)
export const CloseIcon = (): ReactNode => (
  <Svg>
    <path d="M6.5 6.5l11 11M17.5 6.5l-11 11" />
  </Svg>
)
export const CopyIcon = (): ReactNode => (
  <Svg>
    <rect x="8" y="8" width="12" height="12" rx="2" />
    <path d="M16 8V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v9a2 2 0 0 0 2 2h3" />
  </Svg>
)
export const RefreshIcon = (): ReactNode => (
  <Svg>
    <path d="M20 7v5h-5M4 17v-5h5" />
    <path d="M6.1 8a7 7 0 0 1 11.8-1L20 12M4 12l2.1 5a7 7 0 0 0 11.8-1" />
  </Svg>
)
export const PlusIcon = (): ReactNode => (
  <Svg>
    <path d="M12 5.5v13M5.5 12h13" />
  </Svg>
)
export const PencilIcon = (): ReactNode => (
  <Svg>
    <path d="M16.5 4.5 19.5 7.5 8 19H5v-3z" />
    <path d="M14 7 17 10" />
  </Svg>
)
export const MoreIcon = (): ReactNode => (
  <svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
    <circle cx="6" cy="12" r="1.6" />
    <circle cx="12" cy="12" r="1.6" />
    <circle cx="18" cy="12" r="1.6" />
  </svg>
)
export const KeyIcon = (): ReactNode => (
  <Svg>
    <circle cx="8" cy="12" r="4" />
    <path d="M12 12h9M17 12v3M20 12v2" />
  </Svg>
)
export const ExternalIcon = (): ReactNode => (
  <Svg>
    <path d="M14 4h6v6M20 4l-9 9" />
    <path d="M18 13v5a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h5" />
  </Svg>
)
export const ApiIcon = (): ReactNode => (
  <Svg>
    <path d="M8 9a3 3 0 1 0 0 6h8a3 3 0 1 0 0-6M8 12h8M12 4v2M12 18v2M4 12H2M22 12h-2" />
  </Svg>
)
export const BarkIcon = (): ReactNode => (
  <Svg>
    <path d="M4.5 4h15A2.5 2.5 0 0 1 22 6.5v9a2.5 2.5 0 0 1-2.5 2.5H11l-4.6 3.6A.7.7 0 0 1 5.3 21v-3h-.8A2.5 2.5 0 0 1 2 15.5v-9A2.5 2.5 0 0 1 4.5 4z" />
  </Svg>
)
export const TrashIcon = (): ReactNode => (
  <Svg>
    <path d="M4 7h16M10 11v6M14 11v6M6 7l1 13h10l1-13M9 7V4h6v3" />
  </Svg>
)
export const HistoryIcon = (): ReactNode => (
  <Svg>
    <circle cx="12" cy="12" r="8.5" />
    <path d="M12 7.5v4.5l3 2" />
  </Svg>
)
