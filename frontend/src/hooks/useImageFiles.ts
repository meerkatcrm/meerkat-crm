import { useEffect, useRef, useState, DragEvent } from 'react';

// Some systems give a HEIC file no type.
const isImage = (file: File) => file.type.startsWith('image/') || /\.(heic|heif)$/i.test(file.name);

/**
 * Takes image files that are dropped on an element, which gets `dropProps`, or pasted
 * anywhere while it is shown and no dialog covers it. Pasted text is left alone.
 */
export function useImageFiles(onFiles: (files: File[]) => void, enabled = true) {
  const [dragging, setDragging] = useState(false);
  const zone = useRef<HTMLDivElement>(null);
  const latest = useRef(onFiles);
  useEffect(() => {
    latest.current = onFiles;
  });

  useEffect(() => {
    if (!enabled) return;
    const handlePaste = (event: ClipboardEvent) => {
      const files = Array.from(event.clipboardData?.files ?? []).filter(isImage);
      if (files.length === 0) return;
      // A dialog on top, such as the one to add a note, takes images of its own.
      const dialogs = document.querySelectorAll('[role="dialog"]');
      if (dialogs.length > 0 && !dialogs[dialogs.length - 1].contains(zone.current)) return;
      event.preventDefault();
      latest.current(files);
    };
    document.addEventListener('paste', handlePaste);
    return () => document.removeEventListener('paste', handlePaste);
  }, [enabled]);

  // Without preventDefault the browser opens a dropped file, navigating away from the app.
  const dropProps = {
    ref: zone,
    onDragOver: (event: DragEvent) => {
      event.preventDefault();
      setDragging(enabled);
    },
    onDragLeave: (event: DragEvent) => {
      if (!event.currentTarget.contains(event.relatedTarget as Node | null)) setDragging(false);
    },
    onDrop: (event: DragEvent) => {
      event.preventDefault();
      setDragging(false);
      const files = Array.from(event.dataTransfer.files).filter(isImage);
      if (enabled && files.length > 0) onFiles(files);
    },
  };
  return { dragging, dropProps };
}
