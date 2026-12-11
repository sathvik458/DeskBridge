import { useState } from 'react'
import { applyTheme, savedTheme, type Theme } from '../theme'
import { Segmented } from './ui'

export function ThemeKeys() {
  const [theme, setTheme] = useState<Theme>(savedTheme)

  return (
    <Segmented<Theme>
      label="Theme"
      value={theme}
      options={[
        { value: 'auto', label: 'Auto' },
        { value: 'light', label: 'Light' },
        { value: 'dark', label: 'Dark' },
      ]}
      onPick={(t) => {
        applyTheme(t)
        setTheme(t)
      }}
    />
  )
}
