import type { AIScanFileCandidate, AIScanWorkGroup } from '@/types';

export function mergeStreamGroups(
  prevGroups: AIScanWorkGroup[],
  incomingGroups: AIScanWorkGroup[],
  editedGroups: Set<string>,
  editedFiles: Set<string>
): AIScanWorkGroup[] {
  if (prevGroups.length === 0) {
    return incomingGroups;
  }
  const prevByKey = new Map(prevGroups.map((g) => [g.groupKey, g]));

  return incomingGroups.map((nextG) => {
    const oldG = prevByKey.get(nextG.groupKey);
    if (!oldG) return nextG;

    const oldFilesByPath = new Map(
      oldG.files.map((f) => [f.filePath, f] as const)
    );
    const mergedFiles: AIScanFileCandidate[] = nextG.files.map((nf) => {
      const of = oldFilesByPath.get(nf.filePath);
      if (!of || !editedFiles.has(nf.filePath)) {
        return nf;
      }
      return {
        ...nf,
        selected: of.selected,
        seasonNumber: of.seasonNumber,
        episodeNumber: of.episodeNumber,
        quality: of.quality,
      };
    });

    if (!editedGroups.has(nextG.groupKey)) {
      return {
        ...nextG,
        files: mergedFiles,
      };
    }

    return {
      ...nextG,
      selected: oldG.selected,
      title: oldG.title,
      mediaType: oldG.mediaType,
      seriesType: oldG.seriesType,
      matchedCatalogItem: oldG.matchedCatalogItem ?? nextG.matchedCatalogItem,
      existingSeriesId: oldG.existingSeriesId,
      existingSeriesTitle: oldG.existingSeriesTitle,
      files: mergedFiles,
    };
  });
}
