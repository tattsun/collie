package agent

import (
	"fmt"
	"strings"
)

// diffContext is how many unchanged lines a hunk shows around a change.
const diffContext = 3

// maxDiffCells bounds the work of one line diff (the lines that differ,
// one side times the other); past it the changed lines are shown as
// removed and added whole.
const maxDiffCells = 4 << 20

// unifiedDiff is a git-style diff of one file's text before and after
// (from is "" for a new file), for agents that report an edit as the two
// texts (ACP's diff content) rather than as a patch.
func unifiedDiff(path, from, to string, created bool) string {
	a, b := splitLines(from), splitLines(to)
	ops := lineOps(a, b)
	var out strings.Builder
	src, dst := "a/"+path, "b/"+path
	if created {
		src = "/dev/null"
	}
	fmt.Fprintf(&out, "diff --git a/%s b/%s\n--- %s\n+++ %s\n", path, path, src, dst)
	// Hunks: runs of changes with up to diffContext lines around them,
	// joined when the unchanged lines between them are few.
	for i := 0; i < len(ops); {
		if ops[i].k == ' ' {
			i++
			continue
		}
		start := max(i-diffContext, 0)
		end := i
		for end < len(ops) {
			if ops[end].k != ' ' {
				end++
				continue
			}
			run := end
			for run < len(ops) && ops[run].k == ' ' {
				run++
			}
			if run == len(ops) || run-end > 2*diffContext {
				end = min(end+diffContext, len(ops))
				break
			}
			end = run
		}
		aStart, bStart := ops[start].a, ops[start].b
		var aLen, bLen int
		for _, op := range ops[start:end] {
			if op.k != '+' {
				aLen++
			}
			if op.k != '-' {
				bLen++
			}
		}
		fmt.Fprintf(&out, "@@ -%s +%s @@\n", hunkRange(aStart, aLen), hunkRange(bStart, bLen))
		for _, op := range ops[start:end] {
			out.WriteByte(op.k)
			out.WriteString(op.t)
			out.WriteByte('\n')
		}
		i = end
	}
	return out.String()
}

// hunkRange is a hunk header's "start,len" for lines from start (0-based).
func hunkRange(start, n int) string {
	if n == 0 {
		return fmt.Sprintf("%d,0", start)
	}
	if n == 1 {
		return fmt.Sprint(start + 1)
	}
	return fmt.Sprintf("%d,%d", start+1, n)
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

// lineOp is one line of a diff: ' ' kept, '-' removed, '+' added, with the
// line numbers (0-based) it is at on either side.
type lineOp struct {
	k    byte
	t    string
	a, b int
}

// lineOps diffs two texts by line: the common start and end are kept, and
// the lines between are matched by their longest common subsequence.
func lineOps(a, b []string) []lineOp {
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	var ops []lineOp
	for i := 0; i < pre; i++ {
		ops = append(ops, lineOp{' ', a[i], i, i})
	}
	x, y := a[pre:len(a)-suf], b[pre:len(b)-suf]
	n, m := len(x), len(y)
	ai, bi := pre, pre
	if n*m > maxDiffCells {
		for _, t := range x {
			ops = append(ops, lineOp{'-', t, ai, bi})
			ai++
		}
		for _, t := range y {
			ops = append(ops, lineOp{'+', t, ai, bi})
			bi++
		}
	} else {
		// lcs[i][j]: the longest common subsequence of x[i:] and y[j:].
		lcs := make([][]int32, n+1)
		for i := range lcs {
			lcs[i] = make([]int32, m+1)
		}
		for i := n - 1; i >= 0; i-- {
			for j := m - 1; j >= 0; j-- {
				if x[i] == y[j] {
					lcs[i][j] = lcs[i+1][j+1] + 1
				} else {
					lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
				}
			}
		}
		i, j := 0, 0
		for i < n || j < m {
			switch {
			case i < n && j < m && x[i] == y[j]:
				ops = append(ops, lineOp{' ', x[i], ai, bi})
				i, j, ai, bi = i+1, j+1, ai+1, bi+1
			case j == m || i < n && lcs[i+1][j] >= lcs[i][j+1]:
				ops = append(ops, lineOp{'-', x[i], ai, bi})
				i, ai = i+1, ai+1
			default:
				ops = append(ops, lineOp{'+', y[j], ai, bi})
				j, bi = j+1, bi+1
			}
		}
	}
	for k := 0; k < suf; k++ {
		ops = append(ops, lineOp{' ', a[len(a)-suf+k], ai, bi})
		ai, bi = ai+1, bi+1
	}
	return ops
}
