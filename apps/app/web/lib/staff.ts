import { useEffect, useState } from 'react'
import { api, type ApiError } from './api'

/** one read for an admin page; a new path keeps the old numbers up until the new ones are here */
export function useStaff<T>(path: string) {
  const [data, setData] = useState<T | null>(null)
  const [error, setError] = useState('')
  useEffect(() => {
    let live = true
    api<T>(path)
      .then((d) => live && (setData(d), setError('')))
      .catch((e) => live && setError((e as ApiError).message || 'Could not load this.'))
    return () => {
      live = false
    }
  }, [path])
  return { data, error }
}
