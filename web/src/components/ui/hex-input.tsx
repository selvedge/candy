import * as React from 'react'
import { fmtHex, parseHex } from '@/lib/hex'
import { cn } from '@/lib/utils'
import { Input } from './input'

export interface HexInputProps extends Omit<React.InputHTMLAttributes<HTMLInputElement>, 'value' | 'onChange'> {
  value: number | null | undefined
  /** Called with a number for valid hex, or null when the box is emptied and `nullable` is set. */
  onValueChange: (v: number | null) => void
  /** Zero-padded display width. */
  digits?: number
  max?: number
  nullable?: boolean
  invalid?: boolean
}

/** Hex number box. Operators may type with or without a 0x prefix; shown uppercase and zero padded. */
export function HexInput({ value, onValueChange, digits = 2, max, nullable, invalid, className, onBlur, ...props }: HexInputProps) {
  // null while not being edited: the box then mirrors the value prop.
  const [text, setText] = React.useState<string | null>(null)
  const shown = text ?? (value === null || value === undefined ? '' : fmtHex(value, digits))
  const parsed = text === null ? null : parseHex(text)
  const bad = text !== null && !(text.trim() === '' && nullable) && (parsed === null || (max !== undefined && parsed > max))
  return (
    <Input
      {...props}
      value={shown}
      invalid={invalid || bad}
      className={cn('font-mono', className)}
      onChange={(e) => {
        const raw = e.target.value
        setText(raw)
        if (raw.trim() === '') {
          if (nullable) onValueChange(null)
          return
        }
        const v = parseHex(raw)
        if (v !== null && (max === undefined || v <= max)) onValueChange(v)
      }}
      onBlur={(e) => {
        setText(null)
        onBlur?.(e)
      }}
    />
  )
}

export interface NumInputProps extends Omit<React.InputHTMLAttributes<HTMLInputElement>, 'value' | 'onChange' | 'type'> {
  value: number | null | undefined
  onValueChange: (v: number | null) => void
  nullable?: boolean
  invalid?: boolean
  /** Factor between the shown and stored value, e.g. 1000 to edit bit/s as kbit/s. */
  scale?: number
}

/** Decimal number box that tolerates being empty or half typed. */
export function NumInput({ value, onValueChange, nullable, invalid, scale = 1, className, onBlur, ...props }: NumInputProps) {
  const [text, setText] = React.useState<string | null>(null)
  const shown = text ?? (value === null || value === undefined ? '' : String(Math.round((value / scale) * 1000) / 1000))
  const num = text === null || text.trim() === '' ? NaN : Number(text)
  const bad = text !== null && !(text.trim() === '' && nullable) && !Number.isFinite(num)
  return (
    <Input
      {...props}
      inputMode="decimal"
      value={shown}
      invalid={invalid || bad}
      className={cn('font-mono', className)}
      onChange={(e) => {
        const raw = e.target.value
        setText(raw)
        if (raw.trim() === '') {
          if (nullable) onValueChange(null)
          return
        }
        const v = Number(raw)
        if (Number.isFinite(v)) onValueChange(Math.round(v * scale))
      }}
      onBlur={(e) => {
        setText(null)
        onBlur?.(e)
      }}
    />
  )
}
