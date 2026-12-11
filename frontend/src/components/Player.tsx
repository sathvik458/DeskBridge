import { useEffect, useState } from 'react'
import { api } from '../api/client'
import type { Material } from '../api/types'
import { useSignedIn } from '../me'

// No download, no right-click save, no picture-in-picture. A screen recorder still
// works, so the viewer's name drifts across the video to trace any leak.
export function Player({ material }: { material: Material }) {
  const me = useSignedIn()
  const [spot, setSpot] = useState({ top: 12, left: 8 })

  useEffect(() => {
    const move = () => setSpot({ top: 8 + Math.random() * 78, left: 4 + Math.random() * 60 })
    const id = setInterval(move, 4000)
    return () => clearInterval(id)
  }, [])

  const audio = material.content_type.startsWith('audio/')
  const stamp = `${me.display_name} · ${me.username} · ${new Date().toLocaleDateString()}`

  return (
    <div className="player" onContextMenu={(e) => e.preventDefault()} style={audio ? { background: 'var(--well)', padding: '1rem' } : undefined}>
      {audio ? (
        <audio src={api.viewURL(material.id)} controls controlsList="nodownload" style={{ width: '100%' }} />
      ) : (
        <video
          src={api.viewURL(material.id)}
          controls
          controlsList="nodownload noremoteplayback"
          disablePictureInPicture
          playsInline
          preload="metadata"
        />
      )}
      {!audio && (
        <span className="player__mark" style={{ top: `${spot.top}%`, left: `${spot.left}%` }} aria-hidden="true">
          {stamp}
        </span>
      )}
    </div>
  )
}
