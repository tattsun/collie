// The characters the room can draw a person's agents as: each picks one
// (SessionPrefs.avatar, shown to others in the user directory), and all
// their crew are drawn as it. Sheep by default: Collie herds them. Their
// sprite sheets are art/chars/<id>.png + .json, drawn with PixelLab and
// loaded only when someone in the room has picked them.
import { lang } from '../i18n'

export interface AvatarDef {
  id: string
  en: string
  ja: string
  /** what it says when tapped, with the sound on (sound.ts) */
  voice?: 'baa' | 'woof'
}

export const AVATARS: AvatarDef[] = [
  { id: 'sheep', en: 'Sheep', ja: 'ひつじ', voice: 'baa' },
  { id: 'lamb', en: 'Lamb', ja: 'こひつじ', voice: 'baa' },
  { id: 'blacksheep', en: 'Black sheep', ja: 'くろひつじ', voice: 'baa' },
  { id: 'alpaca', en: 'Alpaca', ja: 'アルパカ' },
  { id: 'goat', en: 'Goat', ja: 'ヤギ', voice: 'baa' },
  { id: 'cat', en: 'Cat', ja: 'ねこ' },
  { id: 'shiba', en: 'Shiba', ja: 'しば犬', voice: 'woof' },
  { id: 'bunny', en: 'Bunny', ja: 'うさぎ' },
  { id: 'panda', en: 'Panda', ja: 'パンダ' },
  { id: 'redpanda', en: 'Red panda', ja: 'レッサーパンダ' },
  { id: 'penguin', en: 'Penguin', ja: 'ペンギン' },
  { id: 'frog', en: 'Frog', ja: 'カエル' },
  { id: 'chick', en: 'Chick', ja: 'ひよこ' },
  { id: 'fox', en: 'Fox', ja: 'きつね' },
  { id: 'tanuki', en: 'Tanuki', ja: 'たぬき' },
  { id: 'bear', en: 'Bear', ja: 'くま' },
  { id: 'koala', en: 'Koala', ja: 'コアラ' },
  { id: 'hamster', en: 'Hamster', ja: 'ハムスター' },
  { id: 'capybara', en: 'Capybara', ja: 'カピバラ' },
  { id: 'otter', en: 'Otter', ja: 'カワウソ' },
  { id: 'pig', en: 'Piglet', ja: 'こぶた' },
  { id: 'owl', en: 'Owl', ja: 'フクロウ' },
  { id: 'dino', en: 'Dino', ja: 'きょうりゅう' },
  { id: 'mushroom', en: 'Mushroom', ja: 'きのこ' },
  { id: 'ghost', en: 'Ghost', ja: 'おばけ' },
  { id: 'astronaut', en: 'Astronaut', ja: 'うちゅうひこうし' },
  { id: 'robot', en: 'Robot', ja: 'ロボット' },
]

export const DEFAULT_AVATAR = 'sheep'

const byId = new Map(AVATARS.map((a) => [a.id, a]))

/** The avatar to draw for a choice: a known one, else the default. */
export function avatarOf(id: string | undefined): AvatarDef {
  return byId.get(id || '') ?? byId.get(DEFAULT_AVATAR)!
}

export function avatarName(a: AvatarDef): string {
  return lang.value === 'ja' ? a.ja : a.en
}
