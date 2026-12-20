import type { SVGProps } from 'react'

export function BackupServerIllustration(props: SVGProps<SVGSVGElement>) {
  return (
    <svg
      width="360"
      height="240"
      viewBox="0 0 360 240"
      fill="none"
      xmlns="http://www.w3.org/2000/svg"
      aria-hidden="true"
      focusable="false"
      {...props}
    >
      <g stroke="#344766">
        <ellipse cx="180" cy="116" rx="172" ry="76" />
        <ellipse cx="180" cy="116" rx="140" ry="58" />
        <path strokeDasharray="3 5" d="M180 0v236M12 116h336" />
      </g>
      <g stroke="#659bff" strokeWidth="1.5">
        <path d="M50 67h55l22 22h18M310 67h-55l-22 22h-18M50 169h55l22-22h18M310 169h-55l-22-22h-18" />
        {[30, 290].map((x) =>
          [49, 151].map((y) => (
            <g key={x + '-' + y} transform={`translate(${x} ${y})`}>
              <rect width="40" height="36" rx="4" fill="#1c3559" />
              <path d="M9 12h22M9 24h22" />
              <circle cx="28" cy="24" r="2" fill="#78e7d3" stroke="none" />
            </g>
          )),
        )}
      </g>
      <g fill="#2258be" stroke="#a4c8ff" strokeWidth="1.5">
        {[116, 88, 60].map((y) => (
          <g key={y} transform={`translate(180 ${y})`}>
            <path d="M-55 0v28c0 11 25 20 55 20s55-9 55-20V0" />
            <ellipse rx="55" ry="20" fill="#4989ff" />
            <path d="M-37 23l6 2" stroke="#fff" strokeWidth="3" strokeLinecap="round" />
          </g>
        ))}
      </g>
      <path
        d="M219 134l33 13v24c0 19-14 32-33 41-19-9-33-22-33-41v-24z"
        fill="#183c52"
        stroke="#78e7d3"
        strokeWidth="2"
      />
      <path
        d="M205 170l10 10 19-21"
        stroke="#78e7d3"
        strokeWidth="4"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  )
}
