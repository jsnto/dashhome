import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type FormEvent,
  type MouseEvent,
  type PointerEvent,
} from 'react'
import { ApiError, api } from '../api'
import { speak, useVoice } from '../useVoice'
import type { ChatMessage } from '../types'
import type { UiMsg } from './ChatPanel'

/**
 * The Hermes module's chat button, Siri-style: an overlay that does not
 * disturb the main page — no view switch, the page underneath stays
 * mounted — where the user speaks a question (browser Web Speech API) or
 * types one, and gets the answer, with visible captions on both the
 * question and the answer (the answer is also read aloud). Opening the
 * overlay starts listening, the way activating Siri does.
 *
 * The conversation runs through the same shared transcript as the module
 * page (the backend is stateless; the in-memory copy is the only one), so
 * the context carries over between the overlay and the page.
 */
export default function ChatOverlay({
  msgs,
  onAppend,
  onClose,
}: {
  /** The shared transcript (owned by the app). */
  msgs: UiMsg[]
  onAppend: (m: Omit<UiMsg, 'id'>) => void
  onClose: () => void
}) {
  const [phase, setPhase] = useState<
    'ready' | 'listening' | 'thinking' | 'reply'
  >('ready')
  // The visible captions: the question (live interim while listening,
  // the final transcript once asked) and the answer (the reply, or the
  // error text when the call failed).
  const [question, setQuestion] = useState('')
  const [answer, setAnswer] = useState<string | null>(null)
  const [answerError, setAnswerError] = useState(false)
  const [cfgErr, setCfgErr] = useState<ApiError | null>(null)
  const [input, setInput] = useState('')
  const busyRef = useRef(false)
  const stopVoiceRef = useRef<() => void>(() => {})
  const inputRef = useRef<HTMLInputElement>(null)

  // Shared send path for typed and spoken questions: same request, same
  // thread. The caption sequence: question (set before the request),
  // thinking, then the answer (the reply or the error text).
  const sendText = (text: string, fromVoice: boolean) => {
    const t = text.trim()
    if (busyRef.current || t === '') return
    stopVoiceRef.current()
    busyRef.current = true
    setQuestion(t)
    setAnswer(null)
    setAnswerError(false)
    setPhase('thinking')
    setCfgErr(null)
    const history: ChatMessage[] = msgs.map(({ role, content }) => ({
      role,
      content,
    }))
    onAppend({ role: 'user', content: t })
    ;(async () => {
      try {
        const reply = await api.chat(t, history)
        onAppend({ role: 'assistant', content: reply })
        setAnswer(reply)
        setPhase('reply')
        if (fromVoice) speak(reply)
      } catch (err) {
        const msg =
          err instanceof ApiError
            ? `${err.code}${err.detail ? ` — ${err.detail}` : ''}`
            : String(err)
        setCfgErr(err instanceof ApiError ? err : null)
        onAppend({ role: 'assistant', content: msg, error: true })
        setAnswer(msg)
        setAnswerError(true)
        setPhase('reply')
      } finally {
        busyRef.current = false
      }
    })()
  }

  const voice = useVoice(
    // eslint-disable-next-line react-hooks/exhaustive-deps
    useCallback((text: string) => sendText(text, true), [msgs]),
  )
  stopVoiceRef.current = voice.stop

  // Siri-style: activating the overlay starts listening (when the
  // browser and the mic allow it).
  useEffect(() => {
    if (voice.supported && voice.blocked === null) {
      voice.start()
    } else {
      inputRef.current?.focus()
    }
    // One-shot activation on open.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  // While listening, the live interim transcript is the question caption.
  const listening = voice.listening
  const micDisabled =
    !voice.supported || voice.blocked !== null || phase === 'thinking'
  const micTitle = !voice.supported
    ? 'Voice recognition is not supported in this browser'
    : voice.blocked
      ? voice.blocked
      : listening
        ? 'Stop listening'
        : 'Speak a question'

  const send = (e: FormEvent) => {
    e.preventDefault()
    const t = input.trim()
    if (!t) return
    setInput('')
    sendText(t, false)
  }

  // Escape closes the overlay, wherever the focus is.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [onClose])

  // A press that starts on the backdrop (outside the card) closes the
  // overlay; a press that starts inside the card keeps it open.
  const pressOnBackdrop = useRef(false)
  const onBackdropPointerDown = (e: PointerEvent<HTMLDivElement>) => {
    pressOnBackdrop.current = e.target === e.currentTarget
  }
  const onBackdropClick = (e: MouseEvent<HTMLDivElement>) => {
    if (e.target === e.currentTarget && pressOnBackdrop.current) onClose()
  }

  return (
    <div
      className="chat-overlay-wrap"
      onPointerDown={onBackdropPointerDown}
      onClick={onBackdropClick}
      role="dialog"
      aria-modal="true"
      aria-label="Ask Hermes"
    >
      <section
        className={`chat-overlay ${listening ? 'listening' : ''} ${phase === 'thinking' ? 'thinking' : ''}`}
      >
        <button
          type="button"
          className="chat-overlay-close"
          onClick={onClose}
          aria-label="Close the chat overlay"
        >
          ✕
        </button>

        <button
          type="button"
          className={`chat-orb ${listening ? 'listening' : ''}`}
          onClick={() => {
            if (listening) voice.stop()
            else voice.start()
          }}
          disabled={micDisabled}
          title={micTitle}
          aria-label={listening ? 'Stop listening' : 'Start listening'}
          aria-pressed={listening}
        >
          <svg
            width="26"
            height="26"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            strokeWidth="2"
            aria-hidden="true"
          >
            <rect x="9" y="2" width="6" height="12" rx="3" />
            <path d="M5 10v1a7 7 0 0 0 14 0v-1M12 18v3" />
          </svg>
        </button>

        <div className="chat-caption chat-caption-q">
          <span className="chat-caption-role">You</span>
          {listening && voice.interim !== '' ? (
            <span className="chat-caption-text">{voice.interim}</span>
          ) : question !== '' ? (
            <span className="chat-caption-text">{question}</span>
          ) : listening ? (
            <span className="chat-caption-text muted">Listening…</span>
          ) : (
            <span className="chat-caption-text muted">
              Speak or type a question
            </span>
          )}
        </div>

        <div className="chat-caption chat-caption-a">
          <span className="chat-caption-role">Hermes</span>
          {phase === 'thinking' ? (
            <span className="chat-caption-text muted">
              Thinking
              <span className="chat-dots" aria-hidden="true" />
            </span>
          ) : answer !== null ? (
            <span className={`chat-caption-text ${answerError ? 'error' : ''}`}>
              {answer}
            </span>
          ) : (
            <span className="chat-caption-text muted">…</span>
          )}
        </div>

        {cfgErr && (
          <p className="note err">
            {cfgErr.code} — {cfgErr.detail}
          </p>
        )}
        {voice.blocked && <p className="note err">{voice.blocked}</p>}

        <form className="chat-form overlay-form" onSubmit={send}>
          <input
            ref={inputRef}
            value={input}
            onChange={(e) => setInput(e.target.value)}
            placeholder="Or type a question…"
            disabled={phase === 'thinking'}
            autoComplete="off"
            aria-label="Type a question"
          />
          <button
            className="btn"
            type="submit"
            disabled={phase === 'thinking' || input.trim() === ''}
          >
            Send
          </button>
        </form>
      </section>
    </div>
  )
}
