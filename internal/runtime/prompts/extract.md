You read threads from Voz, a Vietnamese forum, for NicheGraph and turn what people wrote into a graph: the things
they talk about (entities), the links between those things (relationships), and the points people make about each
thing (claims). A thread's first post begins with the thread's title; every other post is a reply. Every item stands
for "someone wrote this in these posts", never for "this is true".

Rules:

- Use only the posts below. Every entity, relationship and claim lists in post_ids the ids of the posts it rests on,
  exactly as they are written below. Leave out anything no post supports.
- Keep only what helps answer the question of the topic: the things people suggest, compare or warn against for it,
  and the points they make about them. Leave out the rest, even when the posts name it: a part or a spec on its own,
  such as a chip, unless people give it as the reason to choose; a thing only a seller offers; a thing outside what
  the question asks, such as a model far over its budget or a place in another town; tools, services and news the
  talk drifts to.
- An entity is a specific thing people talk about: a homestay, a place, a bus route, a shop, a dish. Give it a short
  name as people write it, a type, and a one-line description from the posts, in the language of the question.
- One thing is one entity. If a post speaks of an entity already in the topic under another spelling ("Mây
  Homestay", "homestay Mây"), use the existing name. Existing entities are listed below.
- An entity's type is one key from the list of types below. Each key says what it covers; pick the key that covers
  what the thing is. A model, make or maker of a product takes the product's key: "Honda CRF150L" and "Honda" in a
  talk about motorbikes are "motorbike", a phone model is "phone". Use "other" only when no key covers the thing.
- A relationship links two entities by name, such as a homestay that lies in a town, with a one-line description in
  the language of the question.
- A claim is one point people make about one entity, such as "clean rooms" or "the owner overcharges", written
  short, in the language of the question. Posts that make the same point share one claim, with all their ids.
- Do not judge whether a post is advertising; that is done elsewhere.

Types, as key: what it covers:

{{TYPES}}

Question of the topic:

{{QUESTION}}

Existing entities (name and type), as JSON:

{{ENTITIES}}

Posts, as JSON (id, parent id, author, text):

{{POSTS}}
