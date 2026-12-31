// The build keeps extensionless imports (bundlers resolve them); Node needs the .js added.
export async function resolve(spec, ctx, next) {
  if (spec.startsWith('.') && !/\.[cm]?js$/.test(spec)) {
    try {
      return await next(spec + '.js', ctx)
    } catch {}
  }
  return next(spec, ctx)
}
