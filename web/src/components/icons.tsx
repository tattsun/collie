import type { JSX } from 'preact'
import { useEffect, useRef } from 'preact/hooks'
import { stillOffScreen } from '../offScreen'

type P = { size?: number; class?: string }

function svg(path: JSX.Element, { size = 16, class: c }: P) {
  return (
    <svg class={'icon ' + (c || '')} width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
      {path}
    </svg>
  )
}

export const IPlus = (p: P) => svg(<path d="M12 5v14M5 12h14" />, p)
export const IBack = (p: P) => svg(<path d="M15 18l-6-6 6-6" />, p)
export const IPulse = (p: P) => svg(<path d="M22 12h-4l-3 9L9 3l-3 9H2" />, p)
export const IChevron = (p: P) => svg(<path d="M9 18l6-6-6-6" />, p)
export const IDown = (p: P) => svg(<path d="M6 9l6 6 6-6" />, p)
export const ISend = (p: P) => svg(<path d="M12 19V5M5 12l7-7 7 7" />, p)
export const IStop = (p: P) => svg(<rect x="6" y="6" width="12" height="12" rx="2" fill="currentColor" stroke="none" />, p)
export const IImage = (p: P) =>
  svg(
    <>
      <rect x="3" y="3" width="18" height="18" rx="2" />
      <circle cx="8.5" cy="8.5" r="1.5" />
      <path d="M21 15l-5-5L5 21" />
    </>,
    p,
  )
export const IClip = (p: P) =>
  svg(<path d="M21.4 11.1l-9.2 9.2a6 6 0 0 1-8.5-8.5l9.2-9.2a4 4 0 0 1 5.7 5.7l-9.2 9.2a2 2 0 0 1-2.8-2.8l8.5-8.5" />, p)
export const ITerminal = (p: P) => svg(<path d="M4 17l6-6-6-6M12 19h8" />, p)
export const IEye = (p: P) =>
  svg(
    <>
      <path d="M2 12s3.6-7 10-7 10 7 10 7-3.6 7-10 7S2 12 2 12z" />
      <circle cx="12" cy="12" r="3" />
    </>,
    p,
  )
export const IFile = (p: P) =>
  svg(
    <>
      <path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z" />
      <path d="M14 2v6h6" />
    </>,
    p,
  )
export const IEdit = (p: P) => svg(<path d="M12 20h9M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4z" />, p)
export const IRename = (p: P) =>
  svg(
    <>
      <path d="M13 7H4a2 2 0 0 0-2 2v6a2 2 0 0 0 2 2h9M20 4v16M17.5 4h5M17.5 20h5" />
      <path d="M6 12h5" />
    </>,
    p,
  )
export const ISearch = (p: P) =>
  svg(
    <>
      <circle cx="11" cy="11" r="7" />
      <path d="M21 21l-4.3-4.3" />
    </>,
    p,
  )
export const IGlobe = (p: P) =>
  svg(
    <>
      <circle cx="12" cy="12" r="10" />
      <path d="M2 12h20M12 2a15 15 0 0 1 0 20M12 2a15 15 0 0 0 0 20" />
    </>,
    p,
  )
export const IBot = (p: P) =>
  svg(
    <>
      <rect x="4" y="8" width="16" height="12" rx="2" />
      <path d="M12 4v4M9 13h.01M15 13h.01" />
    </>,
    p,
  )
export const IList = (p: P) => svg(<path d="M9 6h11M9 12h11M9 18h11M4 6h.01M4 12h.01M4 18h.01" />, p)
export const IPlug = (p: P) => svg(<path d="M9 2v6M15 2v6M6 8h12v4a6 6 0 0 1-12 0zM12 18v4" />, p)
export const IBolt = (p: P) => svg(<path d="M13 2L3 14h9l-1 8 10-12h-9z" />, p)
export const ICheck = (p: P) => svg(<path d="M20 6L9 17l-5-5" />, p)
export const IX = (p: P) => svg(<path d="M18 6L6 18M6 6l12 12" />, p)
export const IMore = (p: P) =>
  svg(
    <>
      <circle cx="5" cy="12" r="1" />
      <circle cx="12" cy="12" r="1" />
      <circle cx="19" cy="12" r="1" />
    </>,
    p,
  )
export const IFolder = (p: P) => svg(<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z" />, p)
export const IFilePlus = (p: P) =>
  svg(
    <>
      <path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z" />
      <path d="M14 2v6h6M12 12v6M9 15h6" />
    </>,
    p,
  )
export const IFolderPlus = (p: P) => svg(<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2zM12 10v6M9 13h6" />, p)
export const IUpload = (p: P) => svg(<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4M17 8l-5-5-5 5M12 3v12" />, p)
export const IDownload = (p: P) => svg(<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4M7 10l5 5 5-5M12 15V3" />, p)
export const ICopy = (p: P) =>
  svg(
    <>
      <rect x="9" y="9" width="13" height="13" rx="2" />
      <path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1" />
    </>,
    p,
  )
export const ILink = (p: P) => svg(<path d="M10 13a5 5 0 0 0 7.5.5l3-3a5 5 0 0 0-7-7l-1.7 1.7M14 11a5 5 0 0 0-7.5-.5l-3 3a5 5 0 0 0 7 7l1.7-1.7" />, p)
export const IBranch = (p: P) =>
  svg(
    <>
      <circle cx="6" cy="5" r="2" />
      <circle cx="6" cy="19" r="2" />
      <circle cx="18" cy="7" r="2" />
      <path d="M6 7v10M18 9a8 8 0 0 1-8 8" />
    </>,
    p,
  )
/** a pull request: a branch that goes into another */
export const IPull = (p: P) =>
  svg(
    <>
      <circle cx="6" cy="5" r="2" />
      <circle cx="6" cy="19" r="2" />
      <circle cx="18" cy="19" r="2" />
      <path d="M6 7v10M18 17V8a3 3 0 0 0-3-3h-4M14 2l-3 3 3 3" />
    </>,
    p,
  )
/** ...that went into it */
export const IMerge = (p: P) =>
  svg(
    <>
      <circle cx="6" cy="5" r="2" />
      <circle cx="6" cy="19" r="2" />
      <circle cx="18" cy="13" r="2" />
      <path d="M6 7v10M6 7a6 6 0 0 0 6 6h4" />
    </>,
    p,
  )
export const IDiff = (p: P) => svg(<path d="M12 3v14M5 10h14M5 21h14" />, p)
export const IChat = (p: P) => svg(<path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z" />, p)
export const IBrain = (p: P) => svg(<path d="M12 4a3 3 0 0 0-3 3 3 3 0 0 0-3 3 3 3 0 0 0 1 5 3 3 0 0 0 5 3V4zM12 4a3 3 0 0 1 3 3 3 3 0 0 1 3 3 3 3 0 0 1-1 5 3 3 0 0 1-5 3" />, p)
export const IShield = (p: P) => svg(<path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z" />, p)
export const IRefresh = (p: P) => svg(<path d="M21 12a9 9 0 1 1-3-6.7L21 8M21 3v5h-5" />, p)
export const IMoon = (p: P) => svg(<path d="M21 12.8A9 9 0 1 1 11.2 3a7 7 0 0 0 9.8 9.8z" />, p)
export const IBell = (p: P) => svg(<path d="M18 8a6 6 0 0 0-12 0c0 7-3 9-3 9h18s-3-2-3-9M13.7 21a2 2 0 0 1-3.4 0" />, p)
/** The bell, crossed out. */
export const IBellOff = (p: P) => svg(<path d="M13.7 21a2 2 0 0 1-3.4 0M18.6 13A17.9 17.9 0 0 1 18 8M6.3 6.3A5.9 5.9 0 0 0 6 8c0 7-3 9-3 9h14M18 8a6 6 0 0 0-9.3-5M2 2l20 20" />, p)
export const ITrash = (p: P) => svg(<path d="M3 6h18M8 6V4h8v2M19 6l-1 14H6L5 6" />, p)
export const IArchive = (p: P) => svg(<path d="M21 8v13H3V8M1 3h22v5H1zM10 12h4" />, p)
export const IUnarchive = (p: P) => svg(<path d="M21 8v13H3V8M1 3h22v5H1zM12 18v-6M9 15l3-3 3 3" />, p)
export const ISpark = (p: P) => svg(<path d="M12 3l2 5 5 2-5 2-2 5-2-5-5-2 5-2z" />, p)

export function Spinner({ size = 14 }: { size?: number }) {
  const el = useRef<HTMLSpanElement>(null)
  useEffect(() => stillOffScreen(el.current!), [])
  return <span ref={el} class="spinner" style={{ width: size, height: size }} />
}
export const IBox = (p: P) =>
  svg(
    <>
      <path d="M21 8l-9-5-9 5 9 5 9-5z" />
      <path d="M3 8v8l9 5 9-5V8M12 13v8" />
    </>,
    p,
  )
export const IHome = (p: P) =>
  svg(
    <>
      <path d="M3 10.5L12 3l9 7.5" />
      <path d="M5 9v11h5v-6h4v6h5V9" />
    </>,
    p,
  )
/** A house with an arrow out of it: what Home started elsewhere. */
export const IFromHome = (p: P) =>
  svg(
    <>
      <path d="M3 10.5L12 3l9 7.5" />
      <path d="M5 9v11h6M19 9v3" />
      <path d="M14 21l7-7M16.5 14H21v4.5" />
    </>,
    p,
  )
export const IAlert = (p: P) => svg(<path d="M12 9v4M12 17h.01M10.3 3.9L1.8 18a2 2 0 0 0 1.7 3h17a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0z" />, p)
export const ISettings = (p: P) =>
  svg(
    <>
      <circle cx="12" cy="12" r="3" />
      <path d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z" />
    </>,
    p,
  )
export const IUsers = (p: P) =>
  svg(
    <>
      <circle cx="9" cy="8" r="3.5" />
      <path d="M2 20a7 7 0 0 1 14 0M16 4.5a3.5 3.5 0 0 1 0 7M22 20a7 7 0 0 0-4-6.3" />
    </>,
    p,
  )
export const ILock = (p: P) =>
  svg(
    <>
      <rect x="5" y="11" width="14" height="10" rx="2" />
      <path d="M8 11V7a4 4 0 0 1 8 0v4" />
    </>,
    p,
  )
export const IExternal = (p: P) => svg(<path d="M15 3h6v6M10 14L21 3M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6" />, p)
export const ICode = (p: P) => svg(<path d="M16 18l6-6-6-6M8 6l-6 6 6 6" />, p)
export const IClock = (p: P) =>
  svg(
    <>
      <circle cx="12" cy="12" r="9" />
      <path d="M12 7v5l3 2" />
    </>,
    p,
  )
export const ISidebar = (p: P) =>
  svg(
    <>
      <rect x="3" y="4" width="18" height="16" rx="2" />
      <path d="M9 4v16" />
    </>,
    p,
  )
export const IHelp = (p: P) =>
  svg(
    <>
      <circle cx="12" cy="12" r="9" />
      <path d="M9.5 9.2a2.6 2.6 0 0 1 5 .9c0 1.7-2.5 2.3-2.5 3.9M12 17h.01" />
    </>,
    p,
  )
export const IPause = (p: P) => svg(<path d="M9 5v14M15 5v14" />, p)
export const IPlay = (p: P) => svg(<path d="M7 4.5v15l12-7.5z" />, p)
/** A comment (people talking about a session, not to its agent). */
export const IComment = (p: P) => svg(<path d="M7.9 20A9 9 0 1 0 4 16.1L2 22zM8 10h8M8 14h5" />, p)
/** Add a reaction: a smiley with a plus. */
export const IReact = (p: P) =>
  svg(<path d="M21 11.5V12a9 9 0 1 1-8.5-9M8 14.5s1.5 2 4 2 4-2 4-2M9 9h.01M15 9h.01M19 2v6M16 5h6" />, p)
export const IReply = (p: P) => svg(<path d="M9 14L4 9l5-5M4 9h10a6 6 0 0 1 6 6v5" />, p)
export const IQuote = (p: P) =>
  svg(<path d="M10 7H6a2 2 0 0 0-2 2v3a2 2 0 0 0 2 2h2v2a2 2 0 0 1-2 2M20 7h-4a2 2 0 0 0-2 2v3a2 2 0 0 0 2 2h2v2a2 2 0 0 1-2 2" />, p)
export const IExpand = (p: P) => svg(<path d="M15 3h6v6M9 21H3v-6M21 3l-7 7M3 21l7-7" />, p)
/** A pane with a panel on its right: beside the chat. */
export const ISide = (p: P) =>
  svg(
    <>
      <rect x="3" y="4" width="18" height="16" rx="2" />
      <path d="M14 4v16" />
    </>,
    p,
  )
/** The room: a floor seen from the front, a door and two windows. */
export const IRoom = (p: P) =>
  svg(
    <>
      <rect x="3" y="4" width="18" height="16" rx="2" />
      <path d="M10 20v-5h4v5M7 9h3M14 9h3" />
    </>,
    p,
  )
/** Several things, put together: four tiles. */
export const IGrid = (p: P) => svg(<path d="M4 4h6v6H4zM14 4h6v6h-6zM4 14h6v6H4zM14 14h6v6h-6z" />, p)
/** Sound on: a speaker with waves. */
export const ISound = (p: P) => svg(<path d="M11 5 6 9H3v6h3l5 4V5zM15.5 8.5a5 5 0 0 1 0 7M18.5 5.5a9 9 0 0 1 0 13" />, p)
/** Sound off: a speaker, crossed. */
export const IMute = (p: P) => svg(<path d="M11 5 6 9H3v6h3l5 4V5zM22 9l-6 6M16 9l6 6" />, p)
export const IIssues = (p: P) =>
  svg(
    <>
      <rect x="3" y="4" width="5" height="16" rx="1.2" />
      <rect x="10" y="4" width="5" height="11" rx="1.2" />
      <rect x="17" y="4" width="4" height="7" rx="1.2" />
    </>,
    p,
  )
