import { useEffect, useLayoutEffect, useRef, useState, type ButtonHTMLAttributes, type ReactNode } from "react"
import { NavLink, useLocation } from "react-router-dom"

export function SquashToggle({
  checked,
  disabled,
  label,
  onChange,
}: {
  checked: boolean
  disabled?: boolean
  label: string
  onChange: (next: boolean) => void
}) {
  const [pressed, setPressed] = useState(false)
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={label}
      disabled={disabled}
      className={`squash-toggle${checked ? " on" : ""}${pressed ? " squashing" : ""}`}
      onPointerDown={() => { if (!disabled) setPressed(true) }}
      onPointerUp={() => setPressed(false)}
      onPointerLeave={() => setPressed(false)}
      onPointerCancel={() => setPressed(false)}
      onClick={() => onChange(!checked)}
    >
      <span className="squash-thumb" />
    </button>
  )
}

export function HoldConfirm({
  label,
  holdingLabel = "Keep holding",
  disabled,
  onConfirm,
}: {
  label: string
  holdingLabel?: string
  disabled?: boolean
  onConfirm: () => void
}) {
  const [progress, setProgress] = useState(0)
  const frame = useRef(0)

  function stop() {
    cancelAnimationFrame(frame.current)
    setProgress(0)
  }

  function start() {
    if (disabled) return
    const began = performance.now()
    const step = (now: number) => {
      const next = Math.min(1, (now - began) / 820)
      setProgress(next)
      if (next >= 1) {
        setProgress(0)
        onConfirm()
        return
      }
      frame.current = requestAnimationFrame(step)
    }
    frame.current = requestAnimationFrame(step)
  }

  return (
    <button
      type="button"
      className="btn hold-confirm"
      disabled={disabled}
      onPointerDown={start}
      onPointerUp={stop}
      onPointerLeave={stop}
      onPointerCancel={stop}
    >
      <span className="hold-fill" style={{ transform: `scaleX(${progress})` }} />
      <span className="hold-label">{progress > 0.04 && progress < 1 ? holdingLabel : label}</span>
    </button>
  )
}

export function ProgressButton({
  pending = false,
  children,
  className = "",
  ...rest
}: ButtonHTMLAttributes<HTMLButtonElement> & { pending?: boolean }) {
  return (
    <button {...rest} className={`${className}${pending ? " is-running" : ""}`} disabled={rest.disabled || pending} aria-busy={pending || undefined}>
      <span className="btn-label">{children}</span>
      <span className="btn-meter" aria-hidden="true" />
    </button>
  )
}

export function PillNav({ items }: { items: Array<{ to: string; label: string; end?: boolean }> }) {
  const location = useLocation()
  const nav = useRef<HTMLElement>(null)
  const [pill, setPill] = useState({ y: 0, height: 0, visible: false })

  const itemKey = items.map((item) => item.to).join("|")
  useLayoutEffect(() => {
    const root = nav.current
    if (!root) return
    const active = root.querySelector<HTMLElement>("[aria-current='page']")
    if (!active) {
      setPill((current) => current.visible ? { ...current, visible: false } : current)
      return
    }
    const parent = root.getBoundingClientRect()
    const box = active.getBoundingClientRect()
    const next = { y: box.top - parent.top, height: box.height, visible: true }
    setPill((current) => current.y === next.y && current.height === next.height && current.visible ? current : next)
  }, [location.pathname, itemKey])

  return (
    <nav ref={nav} className="pill-nav" aria-label="Workspace">
      <span className="pill" style={{ transform: `translateY(${pill.y}px)`, height: pill.height, opacity: pill.visible ? 1 : 0 }} />
      {items.map((item) => (
        <NavLink key={item.to} to={item.to} end={item.end} className="pill-link">{item.label}</NavLink>
      ))}
    </nav>
  )
}

export function SkeletonHandoff({ ready, children, lines = 4 }: { ready: boolean; children: ReactNode; lines?: number }) {
  if (!ready) {
    return (
      <div className="skeleton-stack" aria-hidden="true">
        {Array.from({ length: lines }, (_, index) => (
          <span key={index} className="skeleton-bar" style={{ width: `${92 - (index % 3) * 14}%` }} />
        ))}
      </div>
    )
  }
  return children
}

export function OriginMenu({
  label,
  value,
  options,
  onChange,
}: {
  label: string
  value: string
  options: Array<{ id: string; label: string }>
  onChange: (id: string) => void
}) {
  const [open, setOpen] = useState(false)
  const [origin, setOrigin] = useState("50% 0px")
  const root = useRef<HTMLDivElement>(null)
  const current = options.find((option) => option.id === value)

  useEffect(() => {
    if (!open) return
    function close(event: MouseEvent) {
      if (!root.current?.contains(event.target as Node)) setOpen(false)
    }
    function onKey(event: KeyboardEvent) {
      if (event.key === "Escape") setOpen(false)
    }
    document.addEventListener("mousedown", close)
    document.addEventListener("keydown", onKey)
    return () => {
      document.removeEventListener("mousedown", close)
      document.removeEventListener("keydown", onKey)
    }
  }, [open])

  return (
    <div ref={root} className="origin-menu">
      <button
        type="button"
        className="origin-trigger"
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={(event) => {
          const rect = event.currentTarget.getBoundingClientRect()
          const x = Math.min(rect.width - 8, Math.max(8, event.clientX - rect.left))
          setOrigin(`${x}px 0px`)
          setOpen((currentOpen) => !currentOpen)
        }}
      >
        <span className="origin-kicker">{label}</span>
        <span>{current?.label ?? "Choose"}</span>
      </button>
      {open ? (
        <div className="origin-panel" role="menu" style={{ transformOrigin: origin }}>
          {options.map((option) => (
            <button
              key={option.id}
              type="button"
              role="menuitemradio"
              aria-checked={option.id === value}
              className={option.id === value ? "origin-item current" : "origin-item"}
              onClick={() => {
                setOpen(false)
                if (option.id !== value) onChange(option.id)
              }}
            >
              {option.label}
            </button>
          ))}
        </div>
      ) : null}
    </div>
  )
}

export function SearchExpand({
  value,
  onChange,
  placeholder,
}: {
  value: string
  onChange: (value: string) => void
  placeholder: string
}) {
  const [open, setOpen] = useState(value.length > 0)
  const input = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (open) input.current?.focus()
  }, [open])

  return (
    <div className={open ? "search-expand open" : "search-expand"}>
      <button type="button" className="search-mark" aria-label="Search" onClick={() => setOpen(true)}>
        <svg viewBox="0 0 20 20" aria-hidden="true">
          <circle cx="8.5" cy="8.5" r="5.25" />
          <path d="M12.5 12.5 L17 17" />
        </svg>
      </button>
      <input
        ref={input}
        value={value}
        placeholder={placeholder}
        aria-label={placeholder}
        onChange={(event) => onChange(event.target.value)}
        onBlur={() => { if (!value) setOpen(false) }}
      />
    </div>
  )
}
