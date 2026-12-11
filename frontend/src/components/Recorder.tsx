import { useEffect, useRef, useState } from 'react'
import { api, sendPiece } from '../api/client'
import { formatDuration } from '../lib'
import { Lamp, Problem, Segmented, Signal } from './ui'

type Source = 'screen' | 'camera'

// About 1 Mbit/s: a whiteboard or slides stay sharp, and an hour comes to roughly
// 450 MB, which keeps storage and the tutor's upload both affordable.
const videoBits = 1_000_000
const pieceEvery = 5000

function pickType(): string | null {
  const wanted = ['video/webm;codecs=vp9,opus', 'video/webm;codecs=vp8,opus', 'video/webm', 'video/mp4']
  return wanted.find((t) => typeof MediaRecorder !== 'undefined' && MediaRecorder.isTypeSupported(t)) ?? null
}

async function capture(source: Source): Promise<MediaStream> {
  if (source === 'camera') {
    return navigator.mediaDevices.getUserMedia({ video: { width: 1280, height: 720, frameRate: 24 }, audio: true })
  }

  // The screen share may or may not carry tab audio, so the tutor's microphone is
  // always added; that's the voice students actually need.
  const screen = await navigator.mediaDevices.getDisplayMedia({ video: { frameRate: 15 }, audio: true })
  try {
    const mic = await navigator.mediaDevices.getUserMedia({ audio: true })
    return new MediaStream([...screen.getVideoTracks(), ...mic.getAudioTracks()])
  } catch {
    return screen
  }
}

// Pieces go up one at a time, in order, while the class runs. Each stays in memory
// until the server says it has it, so a dropped connection only delays the upload.
export function Recorder({ meeting, onSaved }: { meeting: string; onSaved: () => void }) {
  const [source, setSource] = useState<Source>('screen')
  const [state, setState] = useState<'idle' | 'recording' | 'saving'>('idle')
  const [startedAt, setStartedAt] = useState(0)
  const [tick, setTick] = useState(0)
  const [made, setMade] = useState(0)
  const [sent, setSent] = useState(0)
  const [problem, setProblem] = useState<string | null>(null)

  const queue = useRef<Blob[]>([])
  const acked = useRef(0)
  const material = useRef<string | null>(null)
  const recorder = useRef<MediaRecorder | null>(null)
  const pumping = useRef(false)

  useEffect(() => {
    if (state !== 'recording') return
    const id = setInterval(() => setTick(Date.now()), 1000)
    return () => clearInterval(id)
  }, [state])

  useEffect(() => {
    if (state === 'idle') return
    const warn = (e: BeforeUnloadEvent) => e.preventDefault()
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [state])

  const pump = async () => {
    if (pumping.current || material.current === null) return
    pumping.current = true
    let wait = 1000
    try {
      while (acked.current < queue.current.length) {
        const n = acked.current
        try {
          const { pieces } = await sendPiece(material.current, n, queue.current[n])
          acked.current = Math.max(acked.current, pieces)
          // Let go of what the server already has; only the index matters now.
          for (let i = 0; i < acked.current; i++) queue.current[i] = new Blob()
          setSent(acked.current)
          wait = 1000
        } catch {
          await new Promise((r) => setTimeout(r, wait))
          wait = Math.min(wait * 2, 15_000)
        }
      }
    } finally {
      pumping.current = false
    }
  }

  const start = async () => {
    setProblem(null)
    const type = pickType()
    if (type === null) {
      setProblem('this browser cannot record; Chrome, Edge or Firefox on a laptop can')
      return
    }

    let stream: MediaStream
    try {
      stream = await capture(source)
    } catch {
      setProblem('recording needs permission to use the screen or camera')
      return
    }

    try {
      const m = await api.startRecording(meeting, type)
      material.current = m.id
    } catch (err) {
      stream.getTracks().forEach((t) => t.stop())
      setProblem(err instanceof Error ? err.message : 'could not start recording')
      return
    }

    queue.current = []
    acked.current = 0
    setMade(0)
    setSent(0)

    const rec = new MediaRecorder(stream, { mimeType: type, videoBitsPerSecond: videoBits, audioBitsPerSecond: 64_000 })
    rec.ondataavailable = (e) => {
      if (e.data.size === 0) return
      queue.current.push(e.data)
      setMade(queue.current.length)
      pump()
    }
    // Ending the share from the browser's own bar should stop us too.
    stream.getVideoTracks()[0]?.addEventListener('ended', () => {
      if (rec.state !== 'inactive') rec.stop()
    })
    rec.onstop = () => {
      stream.getTracks().forEach((t) => t.stop())
      finish()
    }

    recorder.current = rec
    rec.start(pieceEvery)
    setStartedAt(Date.now())
    setState('recording')
  }

  const finish = async () => {
    setState('saving')
    // The last piece arrives just before onstop; give the pump time to drain it.
    while (acked.current < queue.current.length) {
      await pump()
      if (acked.current < queue.current.length) await new Promise((r) => setTimeout(r, 1000))
    }
    try {
      if (material.current) await api.finishRecording(material.current)
      onSaved()
    } catch (err) {
      setProblem(err instanceof Error ? err.message : 'the recording is up, but could not be closed; it will close itself shortly')
    } finally {
      material.current = null
      recorder.current = null
      setState('idle')
    }
  }

  const stop = () => {
    if (recorder.current && recorder.current.state !== 'inactive') recorder.current.stop()
  }

  if (state === 'idle') {
    return (
      <div className="stack" style={{ gap: '.8rem' }}>
        <div className="row row--start">
          <Segmented<Source>
            label="What to record"
            value={source}
            options={[
              { value: 'screen', label: 'Screen + mic' },
              { value: 'camera', label: 'Camera' },
            ]}
            onPick={setSource}
          />
          <Signal onClick={start}>Start recording</Signal>
        </div>
        <span className="muted" style={{ fontSize: '.8rem' }}>
          Saved to this class as you go, so a closed tab only loses the last few seconds.
        </span>
        <Problem text={problem} />
      </div>
    )
  }

  return (
    <div className="row">
      <div className="stack" style={{ gap: '.3rem' }}>
        {state === 'recording' ? (
          <span className="rec readout" style={{ fontSize: '1.8rem' }}>
            {formatDuration(((tick || Date.now()) - startedAt) / 1000)}
          </span>
        ) : (
          <Lamp hot>Saving the last pieces…</Lamp>
        )}
        <span className="muted num" style={{ fontSize: '.8rem' }}>
          {sent} of {made} pieces uploaded
        </span>
      </div>
      <div className="transport">
        <figure>
          <button type="button" className="stop" onClick={stop} disabled={state !== 'recording'} aria-label="Stop recording">
            ■
          </button>
          <figcaption>Stop</figcaption>
        </figure>
      </div>
      <Problem text={problem} />
    </div>
  )
}
