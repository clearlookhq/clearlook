/* Saved insights and dashboards, as the API returns them (PRD 10.11). */
export type InsightKind = 'trends' | 'funnels' | 'retention' | 'paths'
export type SavedInsight = {
  id: number
  name: string
  kind: InsightKind
  description: string
  def: Record<string, unknown>
  updated_at: string
  deleted_at: string | null
  deleted_by: string | null
  dashboards?: string[]
}
export type Tile = { id: string; type: 'insight' | 'text' | 'heading' | 'web'; insight_id?: number; text?: string; w: 1 | 2 | 3; preset?: string; web?: { card: 'overview' | 'breakdown' | 'goals' | 'funnel'; dimension?: string; funnel_id?: string; title?: string } }
export type Dashboard = {
  id: number
  name: string
  description: string
  tags: string[]
  certified: boolean
  owner: string
  layout: Tile[]
  filters: { preset?: string }
  timezone: string | null
  template: string | null
  updated_at: string
  insights?: SavedInsight[]
}
export const KIND_LABEL: Record<InsightKind, string> = { trends: 'Trend', funnels: 'Funnel', retention: 'Retention', paths: 'Paths' }
export const newId = () => Math.random().toString(36).slice(2, 10)
