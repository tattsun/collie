// What `@collie/brand` is in this build: Collie's mark and name. Another
// build can point the alias at its own (vite.config.ts, tsconfig.json).
// Unlike `@collie/modules`, it is part of the page everyone loads, the
// sign-in page included.

/** Where the brand shows: the list's header, or the sign-in page's card. */
export type BrandPlace = 'list' | 'sign-in'

export function Brand({ where }: { where: BrandPlace }) {
  if (where === 'list') {
    return (
      <>
        <img src="/icon.svg" width={22} height={22} alt="" />
        <span>Collie</span>
      </>
    )
  }
  return (
    <>
      <img src="/icon.svg" width={48} height={48} alt="" />
      <h1>Collie</h1>
    </>
  )
}
