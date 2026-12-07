// DIGENERATE oleh plugins/cms-types.mjs dari blueprint CMS. Jangan diedit.
interface CmsSeo { meta_title?: string; meta_description?: string; meta_canonical?: string; robots?: string[]; meta_featured_image?: CmsAsset | null; meta_author?: string; meta_author_id?: string; sitemap_priority?: string; sitemap_changefreq?: string }
interface CmsTerm { id: string; title?: string; slug?: string; taxonomy: string; data: Record<string, any>; [k: string]: any }
interface CmsAsset { url: string; alt?: string; width?: number; height?: number; loading?: string; title?: string; mime_type?: string; [k: string]: any }
type CmsEntry<T> = import('./cms').Entry & CmsSeo & T & { url: string; data: T; seo: CmsSeo };
declare namespace Cms {
  type Navigation = { "header": { "image"?: CmsAsset | null; "menu_loop"?: Array<{ "menu_label"?: string; "menu_url"?: string; }>; }; "footer": { "menu_loop"?: Array<{ "menu_label"?: string; "menu_url"?: string; }>; }; "sidebar-admin": any; };
  type Global = { "footer": { "footer_logo"?: CmsAsset | null; "footer_desc"?: string; }; };
  type Collection = { "pages": CmsEntry<{ "news_label"?: string; "news_button_label"?: string; "news_button_link"?: string; "skill_loop"?: Array<{ "author_mode"?: boolean; "skill_image"?: CmsAsset | null; "skill_title"?: string; "skill_desc"?: string; "author_name"?: string; }>; "profile_image"?: CmsAsset | null; "profile_name"?: string; "profile_desc"?: string; "profile_experience_loop"?: Array<{ "experience_title"?: string; "experience_desc"?: string; }>; "picture"?: CmsAsset | null; "name"?: string; "role"?: string; "desc"?: string; "skill_label"?: string; "skill_loop"?: Array<{ "skill_name"?: string; }>; "bio_header"?: string; "bio_image"?: CmsAsset | null; "bio_content"?: string; "overview_title"?: string; "overview_desc"?: string; ""?: Record<string, any>; "social_media_loop"?: Array<{ "social_media"?: string; "social_media_link"?: string; }>; }>[]; "blog": CmsEntry<{ "news_content"?: string; "selected_news_taxonomy"?: CmsTerm | null; }>[]; };
  type Taxonomy = { "news_taxonomy": Array<Record<string, any> & {  }>; };
}
