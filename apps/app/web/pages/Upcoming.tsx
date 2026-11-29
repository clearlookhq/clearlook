/* An honest place-holder: the entry stays in the fixed navigation (PP-05),
 * and says what comes and when, instead of hiding or faking it. */
export function Upcoming({ title, step }: { title: string; step: string }) {
  return (
    <div className="mx-auto flex max-w-[560px] flex-col items-start px-6 py-24">
      <h1 className="text-2xl text-fg-1">{title}</h1>
      <p className="mt-2 text-lg text-fg-2">
        {title} is part of this release and is being built now. It follows {step === 'dashboards' ? 'funnels and retention' : 'retention'} in the build order.
      </p>
      <p className="mt-4 text-md text-fg-3">Everything you collect today will show here once it lands; nothing needs to change on your site.</p>
    </div>
  )
}
