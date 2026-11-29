import { useResource, type Project } from './api'

export type Cohort = { id: number; name: string; kind: 'static' | 'dynamic'; def: unknown; status: 'ready' | 'calculating' | 'error'; error: string; members: number; calculated_at: string | null; created_at: string; created_by: string }

/** the project's cohorts, for pickers */
export function useCohorts(project: Project) {
  return useResource<{ cohorts: Cohort[] }>(`/api/projects/${project.id}/cohorts`)
}

/** "People" choices for an insight: everyone, or in / not in each cohort */
export const peopleOptions = (list: Cohort[] = []) => [
  { id: '', label: 'Everyone' },
  ...list.flatMap((c) => [
    { id: `in:${c.id}`, label: `In ${c.name}` },
    { id: `not_in:${c.id}`, label: `Not in ${c.name}` },
  ]),
]

/** breakdown choices: each cohort splits the answer into its members and everyone else */
export const cohortBreakdowns = (list: Cohort[] = []) => list.map((c) => ({ id: `cohort:${c.id}`, label: `${c.name} or not` }))
