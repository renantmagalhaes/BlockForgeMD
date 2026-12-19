import { useEffect, useLayoutEffect, useId, useState, type KeyboardEvent } from 'react'

// Keep typing focus in the input, including when suggestions are portaled.
export function useTagNavigation(tags: string[], query: string, open: boolean, select: (tag: string) => void) {
  const id = useId()
  const [active, setActive] = useState<string | null>(null)
  const index = open && active !== null ? tags.indexOf(active) : -1
  const activeId = index < 0 ? undefined : `${id}-${index}`

  useLayoutEffect(() => { setActive(null) }, [query])
  useLayoutEffect(() => { if (!open) setActive(null) }, [open])
  useEffect(() => {
    if (activeId) document.getElementById(activeId)?.scrollIntoView({ block: 'nearest' })
  }, [activeId])

  function navigate(e: KeyboardEvent<HTMLInputElement>) {
    if (e.nativeEvent.isComposing || !tags.length) return
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      e.stopPropagation()
      const next = e.key === 'ArrowDown' ? index + 1 : index <= 0 ? tags.length - 1 : index - 1
      setActive(tags[next % tags.length])
    } else if (e.key === 'Enter' && index >= 0) {
      e.preventDefault()
      e.stopPropagation()
      setActive(null)
      select(tags[index])
    }
  }

  return {
    navigate,
    input: {
      role: 'combobox', 'aria-autocomplete': 'list' as const, 'aria-expanded': open && tags.length > 0,
      'aria-controls': open && tags.length > 0 ? id : undefined, 'aria-activedescendant': activeId,
    },
    list: { id, role: 'listbox' },
    option: (i: number) => ({
      id: `${id}-${i}`, role: 'option', tabIndex: -1, 'data-tag-active': i === index || undefined,
    }),
  }
}
