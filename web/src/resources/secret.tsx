import { useEffect, useId, useState } from 'react'

const showMs = 10_000

// SecretInput is a form field that hides its value until the eye is pressed.
export function SecretInput({
  label,
  value,
  placeholder,
  required,
  onChange,
}: {
  label: string
  value: string
  placeholder?: string
  required?: boolean
  onChange: (value: string) => void
}) {
  const id = useId()
  const [shown, setShown] = useState(false)
  useHideLater(shown, () => setShown(false))

  return (
    <div className="secret-field">
      <label htmlFor={id}>{label}</label>
      <div className="secret-input">
        <input
          id={id}
          type={shown ? 'text' : 'password'}
          autoComplete="off"
          spellCheck={false}
          value={value}
          placeholder={placeholder}
          required={required}
          onChange={(event) => onChange(event.target.value)}
        />
        <EyeButton label={label} shown={shown} disabled={value === ''} onClick={() => setShown(!shown)} />
      </div>
    </div>
  )
}

function useHideLater(shown: boolean, hide: () => void) {
  useEffect(() => {
    if (!shown) {
      return
    }
    const timer = window.setTimeout(hide, showMs)
    return () => window.clearTimeout(timer)
    // The countdown starts when the value appears, not on every render.
    // oxlint-disable-next-line react-hooks/exhaustive-deps
  }, [shown])
}

function EyeButton({
  label,
  shown,
  disabled,
  onClick,
}: {
  label: string
  shown: boolean
  disabled: boolean
  onClick: () => void
}) {
  const action = shown ? `Hide ${label}` : `Show ${label} for 10 seconds`
  return (
    <button type="button" className="eye-button" aria-label={action} title={action} disabled={disabled} onClick={onClick}>
      <svg viewBox="0 0 24 24" aria-hidden="true">
        <path d="M2 12s3.6-7 10-7 10 7 10 7-3.6 7-10 7S2 12 2 12Z" />
        <circle cx="12" cy="12" r="3" />
        {shown ? <path d="m4 4 16 16" /> : null}
      </svg>
    </button>
  )
}
