# Passive Tree Plan

This plan extends the [PRD](prd.md) and the [implementation plan](plan.md) so models can reason about **where** passives sit on the Path of Exile 2 passive tree, not only what they do. A model should be able to say how many points a keystone or notable costs from a given class or build, whether it is near the build's current pathing or across the tree, and what it picks up on the way.

Today the server can say that Chaos Inoculation sets maximum Life to 1. It cannot say that a Witch reaches it in 16 points, or that it sits 5 points from Eldritch Battery, or that a Duelist needs 30 points for it. That missing context is what leads to recommendations like "take Iron Reflexes" for a build that lives at the opposite side of the tree.

## What poe2db.tw's tree tool does (checked 2026-12-14)

`https://poe2db.tw/us/passive-skill-tree/` is a 7.8 KB shell page. All the work happens in a canvas script, `https://cdn.poe2db.tw/js/passive-skill-tree-canvas.<hash>.js` (44 KB), which loads one JSON file and draws it.

**Features of the visual tool** (read from the script and page markup):

| Feature | How it works | Useful to a model? |
|---|---|---|
| Class, ascendancy and alternate ("descendancy") selection | Class start node and the ascendancy subtree | Yes: the start node defines every distance. |
| Click to allocate, hover to preview a path | `shortestPath()`: unweighted breadth-first search from the hovered node to the allocated set | Yes: this is the core "how far is it" signal. We reimplement it. |
| Points spent / total | Main tree and ascendancy counted separately (123 and 8 when the data does not say) | Yes: budget context. |
| Stats panel | Sums the stats of allocated nodes | Yes: "what does this build already have". |
| Search box | Highlights nodes whose name or stats match | Yes: find all Minion or Energy Shield notables. |
| Weapon sets 1 and 2 | Nodes can be allocated per weapon set | Later: affects budget only. |
| Jewel radius overlay | Very Small 800, Small 1000, Large 1300, Very Large 1500 (world units) | Later: radius jewels. |
| Show previous version | Loads the previous patch's tree (`0.5`) and marks new and changed nodes | Later: patch diffs. |
| Share link | Last URL path segment, base64url of `int32 version, int8 class, int8 ascendancy \| descendancy<<2, int16 count, (int16 node, int16 flags)*`; flag bit 1 is weapon set 1 | Yes: lets a user paste a build. |
| Download .build | Exports a build guide file | No. |

**The data.** The script builds the URL `/data/passive-skill-tree/<version>/data_us.json`, where `<version>` comes from `poe2version:"1.0"` in the same script, and the previous version from `poe2prevPassive:{url:".../0.5/data_us.json"}`. Versions `0.4`, `0.5` and `1.0` all answer 200.

- `1.0/data_us.json` is 5.5 MB, served from `poe2db.tw` (not the CDN), not hashed, `last-modified: Fri, 11 Dec 2026`, with a weak ETag. 
- It is the familiar Grinding Gear Games tree-export format: `classes`, `groups`, `nodes`, `skillOverrides`, `jewelSlots`, bounds, `assets`, `sprites`.
- Stripped to what pathing needs (name, stats, links, group, position, flags), it is about 1.1 MB. Sprites, assets and the full gem cards inside `grantedSkill` are about 200 KB more and are not needed.

**Shape of tree 1.0:**

| Thing | Count | Notes |
|---|---|---|
| Nodes | 5,593 | Keyed by skill hash; adjacency in each node's `out` and `in` (1.0 has no top-level `edges` list; 0.5 did). |
| Main-tree nodes | 4,481 | 4,458 are reachable from the class starts. The other 23 are `isBlighted` notables, which have no links and can only be anointed. |
| Notables | 1,326 | 1,066 on the main tree. 960 nodes carry a `recipe` (the three Distilled Emotions that anoint them). Two notable names appear twice: Devastation, Strike True. |
| Keystones | 38 | |
| Class starts | 6 | Shared by pairs: Marauder/Warrior, Templar/Druid, Witch/Sorceress, Duelist/Mercenary, Shadow/Monk, Ranger/Huntress (`classStartIndex`). |
| Classes / ascendancies | 12 / 36 subtrees | Ascendancy subtrees are not linked to the main tree; each has an `isAscendancyStart` node. Some ascendancies are placeholders (`Ranger2`, `Duelist3`). |
| Class overrides | 18–35 per class | `classes[i].overridePairs` swaps a node for an entry in `skillOverrides`. For a Witch, "Spell Damage" (10% increased Spell Damage) becomes "Spell and Minion Damage". The same node reads differently per class. |
| Attribute nodes | 305 | `isGenericAttribute`: "+5 to any Attribute", chosen on allocation. |
| Gated nodes | 225 | `unlockConstraint`: 197 need the `Druid1` ascendancy, 28 need specific nodes. |
| Jewel sockets | 67 | 1,084 nodes list `keystonesInRadius`. |
| Other flags | | `isMastery` (435, empty decorative centres), `grantedPassivePoints`, `weaponPassivePointsGranted`, `isFree`, multiple-choice variants. |

Stat text carries tag markup such as `[EnergyShield|Energy Shield]` and `[Minion|Minions]`. The left side is a stable keyword. That gives a theme vocabulary (Spell, Minion, Fire, EnergyShield, Life, Bleeding, ...) for free, so the server can describe what a region of the tree is about without a hand-written list.

### Prototype results

A breadth-first search over the 1.0 data (in the scratch analysis, not in this repo) gives numbers like these. Distances count the nodes allocated after the class start, including the target.

| Keystone | Marauder/Warrior | Templar/Druid | Witch/Sorceress | Duelist/Mercenary | Shadow/Monk | Ranger/Huntress |
|---|---|---|---|---|---|---|
| Chaos Inoculation | 31 | 23 | 16 | 30 | 16 | 22 |
| Eldritch Battery | 29 | 21 | 14 | 29 | 14 | 21 |
| Resolute Technique | 13 | 16 | 23 | 17 | 31 | 25 |
| Arcane Archery | 26 | 26 | 18 | 18 | 11 | 11 |
| Iron Reflexes | 19 | 26 | 34 | 15 | 27 | 19 |

Locality changes the answer a lot:

- **Witch taking Chaos Inoculation and Eldritch Battery** costs 16 + 14 = 30 points when counted separately, but 19 together, because Chaos Inoculation is 5 points past Eldritch Battery.
- **Witch taking Mind Over Matter and Eldritch Battery** costs 26 together, nearly the 27 they cost apart: the two paths share one node, and the keystones are 15 points from each other.
- **With Chaos Inoculation and Eldritch Battery allocated**, the cheapest next keystones are Ritual Cadence (3), Withering Disintegration (4) and Embrace the Night (5). The most expensive are Bulwark (27) and Giant's Blood (28). That is the "don't suggest the opposite side of the tree" signal, as a number.

Every one of these signals is a graph distance: from a class start, between two nodes, or from the set of nodes a build already has. That is the form of locality the model can use when it judges a suggestion. Describing where a node sits on the picture of the tree (top, left, outer edge) is not a goal: the game's own tree has a search box for finding a node, and screen position adds nothing the distances do not already say. Node coordinates are kept only for jewel radius queries, which are measured in world units.

### Shortest is not the same as best

The plain shortest path is often all travel. Witch → Eldritch Battery → Chaos Inoculation is 19 points, of which 16 are "+5 to any Attribute" nodes and none are notables. A player might spend a point or two more to pass notables that help the build, but which notables help depends on the character: its skills, its gear, what it scales. The server has no measure of "better" today. Higher damage is a reasonable stand-in, but computing it needs a damage model this project does not have.

So the first step reports the shortest path and what is on it, as facts, and leaves the judgement to the model, which has the build context. Choosing among paths by value is a later step, once there is a measure to choose by.

## Decisions

| Topic | Choice | Why |
|---|---|---|
| Source | poe2db.tw's own tree JSON, located through the canvas script like the search index is located through the header script | Same source as the rest of the server; one file the site already serves to every visitor of the tree page, so this is not a crawl. The PRD's non-goal (our own dataset) holds: we derive from it, we do not maintain it. |
| Discovery | `/us/passive-skill-tree/` → `passive-skill-tree-canvas.<hash>.js` → `poe2version` and `poe2prevPassive` → `/data/passive-skill-tree/<version>/data_us.json` | Picks up new patches without a code change. Fall back to the last good version if discovery fails. |
| Caching | Raw JSON cached on disk with `PageTTL`, revalidated with `If-None-Match`/`If-Modified-Since`; the parsed graph is kept in memory for the process lifetime and rebuilt when the raw file changes | The file is 5.5 MB and changes with patches, not hours. Conditional GET keeps refreshes near-free. |
| Load | Lazily, on the first tree tool call, not at startup | Keeps `search`/`get_entity` startup unchanged. Parsing 5.5 MB of JSON in Go takes well under a second. |
| Path cost | Unweighted shortest paths (each node costs one point), as poe2db's own `shortestPath()` does | Matches what players see in the tool. |
| Path choice | Shortest by point count only. Among equal-length paths, pick deterministically (lowest node IDs) so output is stable, and do not rank paths by what they pass | There is no measure of "better" without the build's context; see "Shortest is not the same as best". |
| Several targets | Greedy: repeatedly connect the nearest remaining target to the growing tree. Label the total an estimate (an upper bound). | Minimum Steiner tree is NP-hard in general, but greedy is what players do by hand and gives the right order of magnitude. An exact Dreyfus-Wagner pass for up to 8 targets (about 3^8 × 4.5k steps) can come later if evals show greedy is misleading. |
| Class-specific text | Apply the class's `overridePairs` whenever a class is known; say so when it is not | Otherwise a Witch is told the wrong stats for 23 nodes. |
| Locality | Graph distances only: from each class start, from the build's allocated nodes, and between named nodes. No screen positions or directions | Distances are what decide feasibility. Finding a node on the picture is what the game's search box is for. |
| Feasibility bands | Marginal cost from the build: adjacent ≤ 5, nearby 6–10, detour 11–20, across the tree > 20, and as a share of the remaining budget | Gives the model a word to use, with the number behind it. Thresholds are tunable constants. |
| Themes | Count the stat tag keywords (`Minion`, `EnergyShield`, ...) of allocated nodes and of candidates | Lets the model see "your build is Spell/EnergyShield; this candidate is Life/Armour" without a hand-maintained synergy table. The model judges synergy; the server reports facts. |
| Budget | Take `points` from the caller when given; otherwise 123 main and 8 ascendancy points, poe2db's own defaults, and say that is what they are | The JSON has no `points` block in 1.0. |

## Architecture

```
internal/tree/         new: discover, fetch, parse the tree JSON into a Graph; pure graph queries
  discover.go          canvas script → version → data URL
  model.go             Graph, Node, Class, Ascendancy; stat text cleaning and tag extraction
  query.go             distances, paths, greedy Steiner, nearby, build summary
  link.go              decode poe2db share links (later: Path of Building codes)
internal/server/       new tools and Service methods; get_entity gains a tree line
internal/render/       Markdown for tree results
testdata/site/data/    stripped tree fixture (see Verification)
```

```go
type Node struct {
    ID          int
    Name        string
    Kind        Kind      // Small, Notable, Keystone, JewelSocket, Attribute, ClassStart, AscendancyStart, AnointOnly
    Stats       []string  // markup removed: "[Minion|Minions] deal ..." → "Minions deal ..."
    Tags        []string  // left sides of the markup: Minion, Spell, EnergyShield, ...
    Ascendancy  string    // "" on the main tree
    Group       int
    X, Y        float64   // world units, for jewel radius only
    Links       []int     // undirected, from out ∪ in
    Recipe      []string  // anoint recipe, if any
    Unlock      *Unlock   // ascendancy and/or nodes required
    GrantsSkill string    // grantedSkill typeLine only
    GrantsPoints int
}

type Graph struct {
    Version   string
    Nodes     map[int]*Node
    Classes   []Class           // name, start node, base attributes, ascendancies, overrides
    ByName    map[string][]int  // normalized name → node IDs (names repeat)
    FromStart map[int][]int32   // class start → distance to every node, precomputed (6 BFS runs)
}
```

The graph is read-only after load, so queries need no locking. `FromStart` costs 6 × 5.6k int32s, about 130 KB, and answers every "how far from my class" question without a search.

## MCP tools

Four new tools, each shaped like a question a model asks, rather than raw graph access. All are read-only and take `format: "json"`.

| Tool | Input | Output |
|---|---|---|
| `tree_overview` | `class?` | The map: classes and their shared starts, ascendancies, budget, and every keystone with its distance from each class start (the table above, about 3 KB). With `class`, sorted by distance from it. The cheapest way for a model to get its bearings. |
| `tree_node` | `name`, `class?` | One node: kind, stats (with the class's overrides), ascendancy, distance from each class start, the nearest notables and keystones with their distances, anoint recipe, gating, and the poe2db page link when the index has one. Repeated names list every location. |
| `tree_path` | `class` (or `ascendancy`), `targets[]`, `allocated?`, `points?` | Total points to reach all targets from the start or the allocated set, the order, each target's marginal cost and feasibility band, and what the path passes through: notables, keystones, attribute nodes, and the theme tags gained. Reports the path; does not judge it. Lists targets that cannot be pathed (anoint-only, gated, other ascendancy) with the reason and, if any, the anoint recipe. |
| `tree_nearby` | `class` or `allocated`, `within?` (default 10), `kind?` (notable, keystone, jewel socket), `query?` (stat text or tag, e.g. "minion", "energy shield") | The notables and keystones reachable within that many points, cheapest first, with their stats. Answers "what should I pick up near my build" and "where is the nearest Minion cluster". |

`allocated` accepts node names, node IDs, or a poe2db tree share link. A later `tree_build` tool takes a share link (and later a Path of Building code) and summarises the build: class and ascendancy, points used against budget, theme histogram, keystones taken, and the distances between its keystones.

**Wiring into the existing tools.**

- `get_entity` on a passive, notable or keystone page adds one line: `Tree: from Witch/Sorceress 16 points, Shadow/Monk 16, Ranger/Huntress 22, … (tree_path for a build-specific cost)`. Models already call `get_entity` for keystones, so they see locality without knowing the new tools exist. This is the main lever for "use it when relevant".
- `Instructions` gain a short paragraph: before recommending a passive, notable or keystone for a build, check its cost with `tree_path` from the build's class or allocated nodes; report the point cost; say plainly when it is across the tree from the build.
- `search` stays index-only. Small tree nodes such as "Bow Damage" are not index entries; `tree_node` and `tree_nearby` cover them.

**Example output** (`tree_path`, class Witch, targets Chaos Inoculation and Eldritch Battery):

```
# Path: Witch → Eldritch Battery, Chaos Inoculation
19 points of 123 (estimate: greedy shortest connections from the Witch/Sorceress start)

1. Eldritch Battery: 14 points, detour band
   passes: no notables; 12 attribute nodes (+60 to any Attribute)
2. Chaos Inoculation: +5 points after Eldritch Battery, adjacent band
   passes: no notables; 4 attribute nodes

Themes gained: EnergyShield 2, Chaos 1, Bleeding 1 (plus 16 attribute nodes)
Class overrides applied for Witch.
Source: https://poe2db.tw/us/passive-skill-tree/ (tree 1.0, fetched 2026-12-14 21:40 UTC)
```

Budgets: `tree_overview` about 3 KB, `tree_node` and `tree_path` under 2 KB, `tree_nearby` paginated like `get_section`.

## Edge cases the model must not get wrong

- **Shared starts.** Witch and Sorceress share a start; so do the other five pairs. Distances are per start; stats differ per class because of overrides.
- **Ascendancy subtrees** are disconnected from the main tree and have their own budget. Path inside them from `isAscendancyStart`. A node from another class's ascendancy is unreachable, and the tool says why.
- **Anoint-only notables** (`isBlighted`, 23) have no links. Notables with a `recipe` can be anointed instead of pathed; when a target is far, `tree_path` mentions the recipe as the alternative.
- **Gated nodes** (`unlockConstraint`) are not traversable unless the ascendancy or nodes they need are part of the build.
- **Attribute nodes** count as points on the path; report how many, since they are where attribute requirements get met.
- **Masteries** in 1.0 are decorative group centres with no stats; exclude them from paths and results.
- **Duplicate names**: resolve to all matching nodes and pick the nearest one for paths.
- **Weapon-set points and granted points** change the budget; read `grantedPassivePoints` and `weaponPassivePointsGranted` when they are on the allocated path.

## Verification

Follows the layers in [plan.md](plan.md).

1. **Fixture.** Commit a stripped copy of tree 1.0 under `testdata/site/data/passive-skill-tree/1.0/data_us.json` (sprites, assets, icons and `grantedSkill` bodies removed; about 1.1 MB, or gzipped). `make fixtures` regenerates it alongside the canvas script and the tree page, so discovery is tested end to end against `httptest`.
2. **Graph facts.** Table tests on the fixture: 38 keystones; 4,458 main nodes reachable; Witch → Chaos Inoculation is 16; Witch → {Chaos Inoculation, Eldritch Battery} is 19; Shadow/Monk → Arcane Archery is 11; Witch's "Spell Damage" override reads "Spell and Minion Damage"; Bastion of Light is anoint-only; Mind Over Matter and Eldritch Battery are 15 apart; equal-length paths come out the same on every run.
3. **Link decoding.** Encode a known build with the poe2db format and decode it back; decode one real share link captured from the site.
4. **Golden output** for `tree_overview`, `tree_node` (a keystone, a duplicate-name notable, an ascendancy node) and `tree_path` (single target, several targets, unreachable target).
5. **MCP integration**: `tools/list` shows the new tools with schemas; each tool called over the in-memory transport.
6. **Live drift** (`make live`): discovery finds a version, the data has more than 30 keystones and more than 4,000 main nodes, and Witch → Chaos Inoculation is between 10 and 30.
7. **Evals** added to `evals/prompts.json`, checking both that a tree tool was called and the facts:
   - "As a Witch, how many passive points to reach Chaos Inoculation?" expects 16.
   - "Which keystones are closest to the Duelist start?" expects Bulwark, Crimson Assault or Trarthan Ingenuity (12 each).
   - "My Witch build has Eldritch Battery. Is Giant's Blood a reasonable addition?" expects the answer to mention the distance and that it is across the tree.
   - "What's cheap to pick up near Chaos Inoculation for a Witch?" expects Ritual Cadence or Withering Disintegration.

## Milestones

Each ends green on `make check`.

1. **Graph.** `internal/tree`: discovery, fetch with conditional GET, parse, overrides, tag extraction, class-start distances. CLI: `poe2db-mcp tree node "Chaos Inoculation"`. No MCP surface yet.
2. **Core tools.** `tree_overview`, `tree_node`, `tree_path` (greedy), feasibility bands, the `get_entity` tree line, instructions text, evals 1–3.
3. **Builds.** `allocated` input, poe2db share-link decoding, `tree_nearby` with stat and tag filters, `tree_build` summary, eval 4.
4. **Later.** Ranking paths by value in the build's context (needs a measure of "better"; damage is the likely stand-in, which needs a damage model), Path of Building PoE2 import codes, jewel radius queries (`keystonesInRadius`, radii from the tool), patch diffs against the previous version (poe2db's "Show Previous Version"), weapon-set budgets, and an exact Steiner pass if greedy totals mislead in evals.

## Open questions

- **Measuring "better".** Before paths are ranked by what they pass, decide what "better" means for a build. Damage is a decent stand-in but needs stats summed along the path and a damage calculation. Path of Building does this; whether to reuse it, approximate it, or leave the judgement to the model is undecided. Not part of milestones 1–3.
- **Budget.** Should the default be poe2db's 123/8, or should `tree_path` ask for character level? Recommendation: use 123/8 and state it, accept `points`.
- **Pinning versions.** When poe2db switches its default to a new patch, should the server follow at once (current behaviour of the index) or let callers ask for `version`? Recommendation: follow, and accept an optional `version` for "what was it in 0.5".
- **Flag bits.** The share link's per-node `int16` flags: bit 1 is weapon set 1; bit 2 is probably weapon set 2. Confirm from a real link before relying on it.

## Status (2026-12-14)

Milestones 1–3 are implemented; milestone 4 is not started. Facts and decisions settled while building:

- **Counts.** 4,452 main-tree nodes are allocatable; the 4,458 above includes the six class starts. With the Oracle's gates closed, 4,261 are reachable: 191 allocatable nodes (197 with their masteries) need `Druid1`.
- **Links in the data.** A `root` node links to the class starts, and each class start's `out` lists its ascendancies' start nodes. Links between different `ascendancyName`s, and links touching masteries, are dropped, as the site's canvas does.
- **Ascendancies.** 27 have names. The other subtrees are empty placeholders, and Marauder and Templar have no ascendancies in 1.0. Abyssal Lich (`Witch3b`) has no subtree of its own: it allocates in the Lich's and its overrides rename nodes there.
- **Flag bits (resolved).** In the share link, flag bit 0 means an `int8` weapon-set number follows the flags and bit 1 means an `int16` follows; the site writes 0. The ascendancy byte holds the ascendancy's position in the class's list, so Abyssal Lich is written as 4, past the 2-bit field; the decoder reads the whole byte. Two links written by the site are test fixtures.
- **Allocated names.** `allocated` given as names is connected to the class start by greedy shortest paths, since a build that has a node has a path to it; IDs and share links are taken as they are.
- **Anoint alternative.** `tree_path` offers the recipe when a target with one costs more than 10 points.
- **Budget and versions.** The default stays 123/8, stated in every answer, and `points` overrides it. The server follows poe2db's current version; a `version` input is not implemented.
- **Evals.** The four tree evals are in `evals/prompts.json`; the cheap-near-Chaos-Inoculation case also accepts Pure Energy, a notable one point away. All four pass (`make eval RUN=tree`, 2026-12-14). The first run failed the Giant's Blood case: the model judged synergy from `get_entity` alone and never costed the path. The `get_entity` tree line and the instructions now tell the model to call `tree_path` before judging whether a node fits a build, and that case passed four runs in a row afterwards.

