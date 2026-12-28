// The state has the issues in brief: without what only an issue's own page
// shows, its description and its history (its details here), which grow with
// every issue there ever was. The page gets them as an issue is opened. An
// issue that changes comes whole, and a server from before this sends all of
// them whole: they aren't marked brief, and there is nothing to get.
//
// This file imports only types, so scripts/issue-details-check.mjs can run it
// as it is.
import type { Issue } from './types'

/** Whether the issue's details are there: as they are now, or (of one still
 *  marked brief) as they were when the page last had them. */
export const hasDetails = (x: Issue) => !x.brief || x.description !== undefined || x.events !== undefined

/** The issues of a new state, with the details the page has already: all is
 *  there of one that didn't change since, and what there is of one that did
 *  shows until its details are here again. */
export function withDetails(was: Map<string, Issue>, now: Issue[]): Issue[] {
  return now.map((x) => {
    const had = x.brief ? was.get(x.id) : undefined
    if (!had || !hasDetails(had)) return x
    const all: Issue = { ...x }
    if (had.description !== undefined) all.description = had.description
    if (had.events !== undefined) all.events = had.events
    if (!had.brief && had.updatedAt === x.updatedAt) delete all.brief
    return all
  })
}

/** Whether an issue that was asked for is to take the place of what the page
 *  has: not if a change came first, or if the issue is gone. */
export const newer = (had: Issue | undefined, got: Issue) => !!had && (had.brief ? got.updatedAt >= had.updatedAt : got.updatedAt > had.updatedAt)
