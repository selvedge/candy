import { cn } from '@/lib/utils'

/** The bonbon. The artwork lives only in public/candy.svg, which is also the favicon. */
export function Logo({ className }: { className?: string }) {
  return <img src="/candy.svg" alt="CANdy" className={cn('size-7', className)} />
}

/** Shark fin over a wave, for the Wireshark command button. */
export function WiresharkIcon({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 24 24" className={cn('size-4', className)} fill="none" aria-hidden="true">
      <path d="M5 16.5 C8.5 14.5 11.5 9.5 12.5 3 C16 6.5 18.3 11.2 19 16.5 Z" fill="currentColor" />
      <path
        d="M2 20 c1.7 -1.6 3.3 -1.6 5 0 s3.3 1.6 5 0 s3.3 -1.6 5 0 s3.3 1.6 5 0"
        stroke="currentColor"
        strokeWidth="1.8"
        strokeLinecap="round"
      />
    </svg>
  )
}
