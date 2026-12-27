import {
  IconArchive,
  IconCode,
  IconFile,
  IconFileAudio,
  IconFileImage,
  IconFilePdf,
  IconFileVideo,
  IconFolder,
  IconLink,
} from '../../components/icons'
import type { CatalogEntry } from '../../types/file-recovery'

export function EntryIcon({ entry }: { entry: CatalogEntry }) {
  if (entry.isDir) return <IconFolder className="bx-entry-folder" />
  if (entry.linkTarget) return <IconLink className="bx-entry-link" />
  const ext = entry.path.slice(entry.path.lastIndexOf('.') + 1).toLowerCase()
  if (['jpg', 'jpeg', 'png', 'webp', 'gif', 'avif', 'svg', 'tiff'].includes(ext))
    return <IconFileImage className="bx-entry-media" />
  if (['mp4', 'mov', 'mkv', 'webm'].includes(ext))
    return <IconFileVideo className="bx-entry-media" />
  if (['wav', 'mp3', 'flac', 'm4a'].includes(ext))
    return <IconFileAudio className="bx-entry-media" />
  if (['tar', 'gz', 'zip', 'zst', '7z', 'bz2', 'xz'].includes(ext))
    return <IconArchive className="bx-entry-archive" />
  if (
    ['ts', 'tsx', 'js', 'sql', 'json', 'go', 'css', 'yml', 'conf', 'yaml', 'html', 'py'].includes(
      ext,
    )
  )
    return <IconCode className="bx-entry-code" />
  if (ext === 'pdf') return <IconFilePdf className="bx-entry-pdf" />
  return <IconFile />
}
