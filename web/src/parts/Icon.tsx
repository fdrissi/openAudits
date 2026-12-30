const paths = {
  today: (
    <>
      <path d="M4 6h16v14H4zM4 10.5h16M8.5 3.5V8M15.5 3.5V8" />
      <path d="M11 14h2v2h-2z" />
    </>
  ),
  schedule: <path d="M4 6h16v14H4zM4 10.5h16M8.5 3.5V8M15.5 3.5V8M8 14h.01M12 14h.01M16 14h.01M8 17h.01M12 17h.01" />,
  checklist: <path d="M8 5H5v16h14V5h-3M8 3h8v4H8zM8.5 13.5l2.5 2.5 4.5-5" />,
  site: (
    <>
      <path d="M12 21s-6.5-6.2-6.5-11a6.5 6.5 0 0 1 13 0c0 4.8-6.5 11-6.5 11z" />
      <circle cx="12" cy="10" r="2.3" />
    </>
  ),
  people: (
    <>
      <circle cx="9" cy="8.5" r="3.5" />
      <path d="M2.5 20a6.5 6.5 0 0 1 13 0M15.5 5.3a3.5 3.5 0 0 1 0 6.4M18 14.6a6.5 6.5 0 0 1 3.5 5.4" />
    </>
  ),
  menu: <path d="M4 7h16M4 12h16M4 17h16" />,
  search: (
    <>
      <circle cx="11" cy="11" r="6.5" />
      <path d="M16 16l5 5" />
    </>
  ),
  eye: (
    <>
      <path d="M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12z" />
      <circle cx="12" cy="12" r="2.8" />
    </>
  ),
  report: <path d="M6 3h8l4 4v14H6zM14 3v4h4M9 12h6M9 16h6" />,
  plus: <path d="M12 5v14M5 12h14" />,
  back: <path d="M15 5l-7 7 7 7" />,
  forward: <path d="M9 5l7 7-7 7" />,
  comment: <path d="M4 5h16v11h-8l-5 4v-4H4z" />,
  flag: <path d="M5 21V4h13l-3 4.5 3 4.5H5" />,
  clock: (
    <>
      <circle cx="12" cy="12" r="9" />
      <path d="M12 7v5.5l3.5 2" />
    </>
  ),
  offline: <path d="M3 3l18 18M8.5 7.2A6 6 0 0 1 17.8 11 4 4 0 0 1 20 17.6M6.2 9.8A4.5 4.5 0 0 0 7 18.5h9" />,
  camera: (
    <>
      <path d="M3.5 7.5h4L9 5h6l1.5 2.5h4V19h-17z" />
      <circle cx="12" cy="13" r="3.5" />
    </>
  ),
  image: <path d="M4 5h16v14H4zM4 16l5-5 4 4 2.5-2.5L20 17M15 9h.5" />,
  attachment: <path d="M19 11.5l-7.2 7.2a4.4 4.4 0 0 1-6.2-6.2l8-8a3 3 0 0 1 4.2 4.2l-7.9 7.9a1.5 1.5 0 0 1-2.1-2.1l7-7" />,
  pen: <path d="M4 20l1-4.5L16 4.5l3.5 3.5-11 11zM13.5 7l3.5 3.5" />,
  arrow: <path d="M5 19L19 5M9.5 5H19v9.5" />,
  overview: <path d="M5 20v-7M12 20V5M19 20v-11" />,
  trends: <path d="M4 4v16h16M7.5 14.5l4-4.5 3 3 5-6.5" />,
  up: <path d="M12 19V5M6 11l6-6 6 6" />,
  down: <path d="M12 5v14M6 13l6 6 6-6" />,
  drag: <path d="M9 6h.01M15 6h.01M9 12h.01M15 12h.01M9 18h.01M15 18h.01" strokeWidth="3" />,
  text: <path d="M5 8V5h14v3M12 5v14M9 19h6" />,
  undo: <path d="M8.5 5L4 9.5 8.5 14M4 9.5h10a5.5 5.5 0 0 1 0 11h-3" />,
  settings: (
    <>
      <path d="M4 7h9M19 7h1M4 17h1M11 17h9" />
      <circle cx="16" cy="7" r="2.8" />
      <circle cx="8" cy="17" r="2.8" />
    </>
  ),
  rules: <path d="M11 6h9M11 12h9M11 18h9M4 6l1.5 1.5L8 4.5M4 12l1.5 1.5L8 10.5M4 18l1.5 1.5L8 16.5" />,
  bell: <path d="M6 16V11a6 6 0 0 1 12 0v5l1.5 2h-15zM10 21h4" />,
  mail: <path d="M4 5.5h16v13H4zM4 7.5l8 6 8-6" />,
  design: <path d="M4 4h16v16H4zM4 9h16M10 9v11" />,
  brand: (
    <>
      <path d="M12 3.5a8.5 8.5 0 1 0 0 17c1.5 0 2-1 1.6-2.2-.5-1.5.4-2.8 2-2.8h1.9a3 3 0 0 0 3-3c0-5-3.8-9-8.5-9z" />
      <path d="M8 9.5h.01M12.5 7.5h.01M7.5 14h.01M16 10.5h.01" />
    </>
  ),
  connection: <path d="M8 3v5M16 3v5M5.5 8h13v3a6.5 6.5 0 0 1-13 0zM12 17.5V21" />,
  share: <path d="M12 15V3.5M7.5 8L12 3.5 16.5 8M5 13v7.5h14V13" />,
  download: <path d="M12 4v11M7.5 10.5L12 15l4.5-4.5M5 20h14" />,
  archive: <path d="M4 5h16v4H4zM5.5 9v10.5h13V9M10 13h4" />,
  more: <path d="M5 12h.01M12 12h.01M19 12h.01" strokeWidth="3" />,
  chevron: <path d="M6 9l6 6 6-6" />,
  pass: <path d="M4 12.5l5 5L20 6.5" />,
  fail: <path d="M6 6l12 12M18 6L6 18" />,
  warning: <path d="M8 3h8l5 5v8l-5 5H8l-5-5V8zM12 7.5v5.5M12 16v.5" />,
  notApplicable: (
    <>
      <circle cx="12" cy="12" r="9" />
      <path d="M8 12h8" />
    </>
  ),
};

export type IconName = keyof typeof paths;

type Props = { name: IconName; small?: boolean; className?: string };

// Always beside words that say the same, so it is hidden from screen readers. Small ones go with 14px text.
export function Icon({ name, small = false, className = '' }: Props) {
  const size = small ? 16 : 20;
  return (
    <svg
      aria-hidden="true"
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={small ? 2.25 : 1.8}
      strokeLinecap="round"
      strokeLinejoin="round"
      className={`shrink-0 ${className}`}
    >
      {paths[name]}
    </svg>
  );
}
