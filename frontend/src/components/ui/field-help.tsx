import { useEffect, useId, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { CircleHelp } from 'lucide-react'

export function FieldHelp({ label, text, id }: { label: string; text: string; id?: string }) {
  const fallbackId = useId()
  const tooltipId = id ?? fallbackId
  const trigger = useRef<HTMLButtonElement>(null)
  const popup = useRef<HTMLDivElement>(null)
  const hideTimer = useRef<number | undefined>(undefined)
  const pinned = useRef(false)
  const [open, setOpen] = useState(false)
  const [position, setPosition] = useState({ left: 0, top: 0, width: 0 })

  function move() {
    const anchor = trigger.current
    if (!anchor) return
    const box = anchor.getBoundingClientRect()
    const width = Math.min(300, window.innerWidth - 24)
    const height = popup.current?.offsetHeight ?? 110
    const left = Math.max(12, Math.min(box.left, window.innerWidth - width - 12))
    const top = box.bottom + 8 + height <= window.innerHeight - 12
      ? box.bottom + 8 : Math.max(12, box.top - height - 8)
    setPosition({ left, top, width })
  }

  function show() {
    window.clearTimeout(hideTimer.current)
    move()
    setOpen(true)
  }

  function hide() {
    if (pinned.current) return
    window.clearTimeout(hideTimer.current)
    hideTimer.current = window.setTimeout(() => setOpen(false), 120)
  }

  useEffect(() => {
    if (!open) return
    move()
    const dismiss = (event: PointerEvent) => {
      if (event.target instanceof Node && !trigger.current?.contains(event.target) && !popup.current?.contains(event.target)) {
        pinned.current = false
        setOpen(false)
      }
    }
    const escape = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        event.stopPropagation()
        pinned.current = false
        setOpen(false)
      }
    }
    window.addEventListener('keydown', escape, true)
    window.addEventListener('pointerdown', dismiss)
    window.addEventListener('scroll', move, true)
    window.addEventListener('resize', move)
    return () => {
      window.clearTimeout(hideTimer.current)
      window.removeEventListener('keydown', escape, true)
      window.removeEventListener('pointerdown', dismiss)
      window.removeEventListener('scroll', move, true)
      window.removeEventListener('resize', move)
    }
  }, [open])

  return (
    <>
      <button ref={trigger} type="button" aria-label={`Справка: ${label}`} aria-describedby={open ? tooltipId : undefined}
        className="inline-flex h-6 w-6 shrink-0 cursor-help items-center justify-center rounded-full border border-[#a698f9]/35 bg-[#a698f9]/10 text-[#c5bcff] hover:bg-[#a698f9]/25 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[#b5a8ff]"
        onPointerEnter={event => { if (event.pointerType === 'mouse') show() }}
        onPointerLeave={hide} onFocus={show} onBlur={() => { pinned.current = false; hide() }}
        onClick={() => { pinned.current = !pinned.current; if (pinned.current) show(); else setOpen(false) }}>
        <CircleHelp aria-hidden="true" size={15} strokeWidth={2} />
      </button>
      {open && createPortal(
        <div ref={popup} role="tooltip" id={tooltipId} style={position}
          onPointerEnter={() => window.clearTimeout(hideTimer.current)} onPointerLeave={hide}
          className="fixed z-[80] rounded-xl border border-[#a698f9]/40 bg-[#262432] px-3.5 py-3 text-left text-[13px] leading-relaxed text-[#eeebfc] shadow-xl">
          {text}
        </div>,
        document.body,
      )}
    </>
  )
}
