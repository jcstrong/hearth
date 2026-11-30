import type { ReactNode } from 'react'

// The icons of the app page's preview row and widget rows, drawn as in the
// settings sample.

function Svg({ children }: { children: ReactNode }) {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={1.8} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      {children}
    </svg>
  )
}

export const EyeIcon = (): ReactNode => (
  <Svg>
    <path d="M2.8 12s3.3-5.5 9.2-5.5 9.2 5.5 9.2 5.5-3.3 5.5-9.2 5.5S2.8 12 2.8 12z" />
    <circle cx="12" cy="12" r="2.5" />
  </Svg>
)

export const CropIcon = (): ReactNode => (
  <Svg>
    <path d="M7 3v14h14M3 7h14v14" />
  </Svg>
)

export const TemplateIcon = (): ReactNode => (
  <Svg>
    <rect x="3" y="3" width="18" height="18" rx="2" />
    <path d="M3 9h18M9 9v12" />
  </Svg>
)
