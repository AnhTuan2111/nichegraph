# Design system names

The Figma file "NicheGraph" and the web code in `web/` use the same names, so a design read with Figwright maps onto
code without guessing (owner, 2026-11-29). The web stack is React, Vite and shadcn/ui (issue #6), so the names follow
shadcn/ui's conventions. Figma holds the values; this file holds the rules for turning a Figma name into a code name.

## Colours and radius

Every colour in a design is a Figma variable, and each variable declares its CSS name as its Web code syntax, which
`get_design_context` reports next to the variable.

| Figma collection | Figma name | CSS variable | Tailwind class |
|---|---|---|---|
| Theme | `background`, `foreground`, `card`, `primary`, `primary-foreground`, `secondary`, `muted`, `muted-foreground`, `accent`, `border`, `ring`, `destructive`, `chart-1` to `chart-4` | the same name with `--`, e.g. `--primary` | shadcn/ui's, e.g. `bg-primary`, `text-muted-foreground` |
| Theme | `radius` | `--radius` | `rounded-md` and its siblings, as shadcn/ui derives them |
| Icon palette | `icon/<colour>` (red, blue, sky, white, grey, magenta, violet, cyan, teal, lime, yellow, orange, brown) | `--icon-<colour>`, e.g. `--icon-red` | `fill-icon-red`, after mapping the variables in `@theme` |

The Theme collection has one mode, dark. A light mode, if it comes, is a second Figma mode and a second CSS block, with
the same names.

## Components

- A Figma component's name in sentence case is its React name in PascalCase and its file name in kebab-case:
  "Nav item" is `<NavItem />` in `web/src/components/nav-item.tsx`.
- A variant property is a prop of the same name in lower case, and each value is its kebab-case string:
  `State=Active` is `state="active"`, `Provider=Gemini API` is `provider="gemini-api"`. A property whose values are
  only `Yes` and `No` is a boolean prop: `Ad=Yes` is `ad`.
- A component that wraps a shadcn/ui primitive keeps the primitive's name and file under `web/src/components/ui/`, and
  its variants take shadcn/ui's values: Figma's Button has `Variant=Default`, `Outline` and `Ghost`. A composite built
  on a primitive of the same name takes shadcn/ui's `App` prefix: "App sidebar" is `<AppSidebar />`.
- Each Figma component states its code name and file in its description, so the mapping can be read in Figma too.
- Icons are Phosphor's `fill` weight. In the interface they come from `@phosphor-icons/react`: Figma's
  `Icon/terminal-window` is `<TerminalWindow weight="fill" />`.
- "Graph node" is not a React component. Its `Type` values are the Entity types: `internal/nodetype/types.json`
  holds each one's key in kebab-case (`photo-spot`), Phosphor icon, `--icon-*` colour and shadow colour, exported
  from the variants, and the model picks every Entity's type from it. A variant added in Figma is added there too,
  with its Vietnamese name in `web/src/graph/type-labels.ts`.
