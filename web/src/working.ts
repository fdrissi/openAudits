import { createContext, use } from 'react';
import { saveAnswer } from './store/audits';
import { store } from './store/db';
import { addFiles, removeFile } from './store/files';

// What the screen of an audit reads and writes: the store of this phone. A practice run of a checklist gives it a
// place in memory instead, so that nothing of it is ever kept or sent.
const phone = {
  practice: false,
  saveAnswer,
  addFiles,
  removeFile,
  savePlace: async (auditId: string, section: number, top: number): Promise<void> => {
    await store().places.put({ auditId, section, top });
  },
  // The bytes of a photo, and whether they are the copy that was asked for.
  photo: async (id: string, copy: string): Promise<{ bytes: ArrayBuffer | undefined; whole: boolean }> => {
    const thumb = await store().thumbs.get(id);
    // Without a small copy this browser cannot open the large one either.
    const own = copy === 'thumb' ? thumb : thumb && (await store().blobs.get(id));
    return { bytes: (own ?? thumb)?.bytes, whole: own !== undefined };
  },
};

export type Working = typeof phone;

export const WorkingContext = createContext<Working>(phone);

export const useWorking = () => use(WorkingContext);
