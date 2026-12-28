// Marks that turn for ever stand still while they are off screen. A long
// conversation is full of them (the step each earlier plan was at), and the
// browser works out where each of them is, 60 times a second, for as long as
// anything on the screen moves that it can't leave to the graphics card.

let seen: IntersectionObserver | undefined

/** Has the element's animation stand still while it is off screen
 *  (.off-screen in styles.css). Returns what stops looking after it. */
export function stillOffScreen(el: Element): () => void {
  seen ??= new IntersectionObserver((entries) => {
    for (const e of entries) e.target.classList.toggle('off-screen', !e.isIntersecting)
  })
  const by = seen
  by.observe(el)
  return () => by.unobserve(el)
}
