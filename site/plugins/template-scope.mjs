// Membuat variabel template tersedia tanpa frontmatter di src/{views,components,layouts}/**/*.astro. Astro tidak punya variabel implisit, jadi plugin ini
// menyisipkan ke frontmatter setiap template:
//   const { data, entry, site, sites, global, navigation, collection, taxonomy } = Astro.locals;
// Konsekuensi: jangan mendeklarasikan ulang nama-nama itu di template.
import { readFile } from 'node:fs/promises';

const PRE = 'const { data, entry, site, sites, global, navigation, collection, taxonomy } = Astro.locals;';

export default function templateScope() {
  return {
    name: 'template-scope',
    enforce: 'pre',
    // Pakai `load`, bukan `transform`: plugin Astro sudah meng-compile .astro di tahap transform. Astro tidak me-load file
    // utamanya sendiri (return null), jadi di sini file dibaca dan preamble disisipkan sebelum Astro memprosesnya.
    async load(id) {
      if (id.includes('?') || !/\/src\/(views|components|layouts)\/.*\.astro$/.test(id.replaceAll('\\', '/'))) return; // ?astro&type=... = modul virtual
      const code = await readFile(id, 'utf8');
      // <Content /> (= @content) tersedia tanpa import di views dan layouts.
      let pre = /\/src\/(views|layouts)\//.test(id.replaceAll('\\', '/')) && !/import\s+Content\s/.test(code) ? `${PRE}\nimport Content from '/src/components/Content.astro';` : PRE;
      // Komponen block (= $content): `content` tersedia tanpa frontmatter; file yang sudah mendeklarasikannya sendiri dibiarkan.
      if (/\/src\/components\/blocks\//.test(id.replaceAll('\\', '/')) && !/\b(const|let|var)\s+(content\b|\{[^}]*\bcontent\b)/.test(code)) pre += '\nconst { content } = Astro.props;';
      return /^---/.test(code) ? code.replace(/^---[^\n]*\n/, (m) => `${m}${pre}\n`) : `---\n${pre}\n---\n${code}`;
    },
  };
}
