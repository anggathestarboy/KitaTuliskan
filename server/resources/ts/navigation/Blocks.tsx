// Field content_block (= cabang isset($field["blocks"]) di entry-field.blade.php): kartu block (drag urut, aktif, hapus)
// dan modal "Add block" (cari, pilih beberapa, preview komponen Astro).
import { arrayMove, useSortable } from '@dnd-kit/sortable';
import { CSS } from '@dnd-kit/utilities';
import { useState } from 'react';
import { Button, Icon, Input, Modal, cn } from '../shared/ui';
import { type Field } from './api';
import { type Bag, type Env, FieldView, type Path, PlainLabel, Switch, blank, errCls, uid, visible } from './Fields';
import { SortList } from './SortList';

type Block = NonNullable<Field['blocks']>[string];

function BlockRow({ block, path, rows, i, env }: { block: Block; path: Path; rows: Bag[]; i: number; env: Env }) {
  const row = rows[i];
  const [shut, setShut] = useState(false);
  const { attributes, listeners, setNodeRef, setActivatorNodeRef, transform, transition, isDragging } = useSortable({ id: String(row._uid) });
  return (
    <div ref={setNodeRef} style={{ transform: CSS.Translate.toString(transform), transition }}
      className={cn('relative rounded-xl border border-zinc-200 dark:border-zinc-700', row._enabled === false && 'opacity-60', isDragging && 'z-20 shadow-xl ring-2 ring-blue-400/40')}>
      <div className="flex items-center gap-2 rounded-t-xl bg-zinc-50 px-3 py-1.5 dark:bg-zinc-900">
        <span ref={setActivatorNodeRef} {...attributes} {...listeners} title="Drag to reorder" aria-label="Drag to reorder" className="shrink-0 cursor-grab touch-none text-zinc-400 active:cursor-grabbing"><Icon name="bars-3" className="size-4" /></span>
        <button type="button" onClick={() => setShut(!shut)} aria-expanded={!shut} className="min-w-0 flex-1 cursor-pointer truncate text-left text-sm font-medium">{block.name}</button>
        <Switch on={row._enabled !== false} title="Enabled" onChange={(v) => env.set([...path, i, '_enabled'], v)} />
        <Button variant="ghost" icon="trash" title="Delete" aria-label="Delete" className="h-6! w-6!"
          onClick={() => { if (confirm('Delete this item? This cannot be undone.')) env.set(path, rows.filter((_, x) => x !== i)); }} />
      </div>
      {/* hidden, bukan unmount: editor Bard di dalamnya tidak di-mount ulang */}
      <div className={cn('grid gap-3 px-3 py-3', shut && 'hidden')}>
        {block.fields.filter((x) => visible(x, row)).map((x) => <div key={x.handle}><FieldView f={x} path={[...path, i, x.handle]} value={row[x.handle]} env={env} /></div>)}
      </div>
    </div>
  );
}

// State modal hilang saat ditutup (Modal hanya merender isinya saat open), jadi pilihan & pencarian selalu mulai kosong.
function Picker({ blocks, add }: { blocks: [string, Block][]; add: (types: string[]) => void }) {
  const [search, setSearch] = useState('');
  const [selected, setSelected] = useState<string[]>([]);
  const [preview, setPreview] = useState<Block | null>(null);
  const [loading, setLoading] = useState(true);
  const toggle = (h: string) => setSelected((s) => (s.includes(h) ? s.filter((x) => x !== h) : [...s, h]));

  if (preview) {
    return (
      <div className="space-y-3">
        <h2 className="text-base font-medium">{preview.name}</h2>
        <div className="relative">
          <iframe src={`/preview/block/${preview.id}`} onLoad={() => setLoading(false)} title="Block preview" className="h-[60vh] w-full rounded-lg border border-zinc-200 bg-white dark:border-zinc-700" />
          {loading && (
            <div role="status" className="absolute inset-0 flex items-center justify-center">
              <span className="size-8 animate-spin rounded-full border-2 border-zinc-300 border-t-zinc-600" />
              <span className="sr-only">Loading preview</span>
            </div>
          )}
        </div>
        <div className="flex justify-end"><Button icon="arrow-uturn-left" onClick={() => setPreview(null)}>Back</Button></div>
      </div>
    );
  }
  const shown = blocks.filter(([, b]) => b.name.toLowerCase().includes(search.toLowerCase()));
  return (
    <div className="space-y-4">
      <h2 className="text-xl font-medium">Content Block</h2>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm text-zinc-500 dark:text-white/70">Choose a block</p>
        {/* Enter tidak boleh men-submit form konten di sekitar modal ini. */}
        <div className="w-full sm:w-64" onKeyDown={(e) => e.key === 'Enter' && e.preventDefault()}>
          <Input small icon="magnifying-glass" placeholder="Search" aria-label="Search blocks" value={search} onChange={(e) => setSearch(e.target.value)} />
        </div>
      </div>
      <div className="grid h-[31.5rem] max-h-[60vh] auto-rows-[10rem] content-start gap-3 overflow-y-auto p-1 sm:grid-cols-2 lg:grid-cols-3">
        {blocks.length === 0 && <p className="text-sm text-zinc-500">No Content Block yet</p>}
        {shown.map(([handle, b]) => (
          <div key={handle} onClick={() => toggle(handle)} className={cn('flex cursor-pointer flex-col items-center rounded-xl border border-zinc-200 p-4 dark:border-zinc-700', selected.includes(handle) && 'ring-2 ring-[var(--color-accent)]')}>
            <button type="button" aria-pressed={selected.includes(handle)} className="flex w-full flex-1 cursor-pointer flex-col items-center justify-center text-center">
              <span className="text-sm font-medium">{b.name}</span>
              <span className="text-xs text-zinc-500">{b.fields.length} {b.fields.length === 1 ? 'field' : 'fields'}</span>
            </button>
            <Button variant="filled" icon="eye" onClick={(e) => { e.stopPropagation(); setLoading(true); setPreview(b); }}>Preview</Button>
          </div>
        ))}
      </div>
      <div className="flex justify-end">
        <Button variant="primary" icon="plus" disabled={selected.length === 0} onClick={() => add(selected)}>Add{selected.length > 0 && ` (${selected.length})`}</Button>
      </div>
    </div>
  );
}

export function BlocksField({ f, path, rows, err, env }: { f: Field; path: Path; rows: Bag[]; err?: string; env: Env }) {
  const [open, setOpen] = useState(false);
  const blocks = f.blocks ?? {};
  const add = (types: string[]) => {
    env.set(path, [...rows, ...types.map((t) => ({ _uid: uid(), _type: t, _enabled: true, ...blank(blocks[t].fields) }))]);
    setOpen(false);
  };
  return (
    <div>
      <PlainLabel f={f} />
      <div className="mt-2 space-y-3">
        <SortList ids={rows.map((r) => String(r._uid))} onSort={(id, to) => env.set(path, arrayMove(rows, rows.findIndex((r) => String(r._uid) === id), to))}>
          {rows.map((row, i) => blocks[String(row._type)] && <BlockRow key={String(row._uid)} block={blocks[String(row._type)]} path={path} rows={rows} i={i} env={env} />)}
        </SortList>
      </div>
      <div className="mt-3 flex justify-end"><Button icon="plus" onClick={() => setOpen(true)}>Add block</Button></div>
      <Modal open={open} onClose={() => setOpen(false)} className="w-[calc(100vw-3rem)] max-w-6xl!">
        <Picker blocks={Object.entries(blocks).sort(([, a], [, b]) => a.name.localeCompare(b.name))} add={add} />
      </Modal>
      {err && <p className={errCls}>{err}</p>}
    </div>
  );
}
