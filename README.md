# Kita Tuliskan

**Kita Tuliskan** is a personal blogging platform built to share stories, thoughts, experiences, and ideas through writing. Designed with a minimalist approach to provide a simple and comfortable reading experience.

## Preview

![Kita Tuliskan](docs/image.png)
![Kita Tuliskan](docs/image2.png)

## Tech Stack

- Go
- React
- Astro

## Getting Started

### Prerequisites

Make sure you have the following installed:

- Go
- Node.js
- npm
- Make

### Installation

Clone the repository:

```bash
git clone https://github.com/anggathestarboy/kitatuliskan.git
cd kitatuliskan
```

Install dependencies:

```bash
make install
```

### Development

Run the development environment:

```bash
make dev
```

## Content Blocks

A Content Block is a page section: fields defined in the admin panel plus one Astro component that displays them.

1. Create it under **Content Block** (name, handle, fields). This creates `site/src/components/blocks/{handle}.astro`; an existing file is never adopted or overwritten.
2. Add a **Content Block** field to a blueprint (top level only; forms ignore it).
3. In the content editor press **Add block**, pick one or more blocks, order them and fill them in.
4. Show them in a view or layout with `<Content />` (no import needed):

```astro
<Content />                                {/* every block of this page, in the editor's order */}
<Content field="content_blocks" />         {/* only this blueprint field */}
<Content of={global.site_settings} />      {/* blocks of another item */}
```

Inside a block component, `content` is available without any frontmatter; read values by field handle:

```astro
<section>
  <h2>{content.cta_header}</h2>
  {content.cta_image && <img src={content.cta_image.url} alt={content.cta_image.alt} />}
</section>
```

Rich text is HTML (`<Fragment set:html={content.body} />`); assets with **Max items** 1 are one object, otherwise a list. A field that was never filled may be empty, so guard images and lists.

Blocks that are switched off, or whose block or component file is gone, are skipped. Block definitions live in the database while components are files, and production needs `astro build` after a new block is created.

## License

This project is intended for personal use and development.