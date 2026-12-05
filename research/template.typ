// Shared Typst helpers for docs in this repo.
//
//   #import "template.typ": concept-doc, node, arrow, callout, kv
//   #show: concept-doc.with(title: "...", subtitle: "...")
//
// Convention: the subtitle carries scope · status · a HARDCODED date. Never
// datetime.today() -- the printed date must not silently change on recompile.

#let accent = rgb("#33475b")
#let muted = rgb("#6b7c93")
#let rule-color = rgb("#c8d2dd")

#let concept-doc(title: "", subtitle: "", body) = {
  set document(title: title)
  set page(
    paper: "a4",
    margin: (x: 2.2cm, top: 2.4cm, bottom: 2.2cm),
    numbering: "1 / 1",
    number-align: center,
  )
  set text(size: 10.5pt, lang: "en", hyphenate: false)
  set par(justify: true, leading: 0.62em)

  show heading: it => {
    set text(font: "DejaVu Sans", fill: accent)
    block(above: 1.5em, below: 0.8em)[#it]
  }
  show heading.where(level: 1): it => {
    set text(font: "DejaVu Sans", size: 13pt, fill: accent, weight: "bold")
    block(above: 1.9em, below: 0.9em)[
      #it
      #v(-0.55em)
      #line(length: 100%, stroke: 0.6pt + rule-color)
    ]
  }
  show heading.where(level: 2): set text(size: 11pt)
  show heading.where(level: 3): set text(size: 10pt)

  show raw.where(block: false): it => box(
    fill: rgb("#f2f5f8"),
    inset: (x: 3pt, y: 0pt),
    outset: (y: 3pt),
    radius: 2pt,
    text(font: "DejaVu Sans Mono", size: 8.8pt, it),
  )
  show raw.where(block: true): it => block(
    fill: rgb("#f7f9fb"),
    stroke: (left: 2pt + rule-color),
    inset: (x: 9pt, y: 8pt),
    radius: 2pt,
    width: 100%,
    text(font: "DejaVu Sans Mono", size: 8.6pt, it),
  )

  show table.cell.where(y: 0): set text(font: "DejaVu Sans", size: 9pt, weight: "bold")
  set table(stroke: (x, y) => (bottom: 0.5pt + rule-color), inset: 6pt)

  show figure.caption: set text(size: 9pt, fill: muted)
  show link: set text(fill: rgb("#1f5f8b"))

  // Title block
  text(font: "DejaVu Sans", size: 17pt, weight: "bold", fill: accent, title)
  if subtitle != "" {
    linebreak()
    v(0.35em)
    text(size: 9.5pt, fill: muted, subtitle)
  }
  v(0.4em)
  line(length: 100%, stroke: 1pt + accent)
  v(1.1em)

  body
}

// Box-arrow sketch primitives, for inline component shapes where a full
// PlantUML diagram would be overkill.
#let node(label, fill: rgb("#f7f9fb")) = box(
  fill: fill,
  stroke: 0.7pt + accent,
  inset: (x: 7pt, y: 5pt),
  radius: 3pt,
  text(font: "DejaVu Sans", size: 8.5pt, label),
)

#let arrow(label: none) = {
  if label == none {
    box(inset: (x: 4pt), text(fill: accent, sym.arrow.r))
  } else {
    box(inset: (x: 4pt))[
      #text(size: 7.5pt, fill: muted, label)
      #linebreak()
      #text(fill: accent, sym.arrow.r)
    ]
  }
}

// A highlighted aside. `kind` sets the accent: "key" (the load-bearing
// insight), "trap" (a footgun), "note".
#let callout(kind: "note", title: none, body) = {
  let palette = (
    key: (rgb("#1f7a4d"), rgb("#f0f9f4")),
    trap: (rgb("#b3261e"), rgb("#fdf2f1")),
    note: (rgb("#c9a227"), rgb("#fdf6e3")),
  )
  let (bar, bg) = palette.at(kind, default: palette.note)
  block(
    fill: bg,
    stroke: (left: 2.5pt + bar),
    inset: (x: 10pt, y: 8pt),
    radius: 2pt,
    width: 100%,
    above: 1.1em,
    below: 1.1em,
  )[
    #if title != none [
      #text(font: "DejaVu Sans", size: 9pt, weight: "bold", fill: bar, title)
      #linebreak()
      #v(0.15em)
    ]
    #body
  ]
}

// Definition-style entry: bold sans term, body indented under it. Spaced
// generously so a run of these reads as a list rather than as prose.
#let kv(key, body) = block(above: 1.0em, below: 1.0em, width: 100%)[
  #text(font: "DejaVu Sans", size: 9pt, weight: "bold", fill: accent, key)
  #v(-0.45em)
  #pad(left: 1.1em, body)
]
