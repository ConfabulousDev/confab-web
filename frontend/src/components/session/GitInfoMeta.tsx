import type { GitInfo } from '@/types';
import { formatRepoName } from '@/utils/formatting';
import { getRepoWebURL, getBranchURL } from '@/utils/git';
import { BranchIcon, CommitOutlineIcon, GitHubOutlineIcon } from '@/components/icons';
import MetaItem from './MetaItem';

interface GitInfoMetaProps {
  gitInfo: GitInfo | null | undefined;
}

function GitInfoMeta({ gitInfo }: GitInfoMetaProps) {
  if (!gitInfo) return null;

  return (
    <>
      {gitInfo.repo_url && (
        <MetaItem
          icon={GitHubOutlineIcon}
          value={formatRepoName(gitInfo.repo_url)}
          href={getRepoWebURL(gitInfo.repo_url) ?? undefined}
        />
      )}
      {gitInfo.branch && (
        <MetaItem
          icon={BranchIcon}
          value={gitInfo.branch}
          href={getBranchURL(gitInfo) ?? undefined}
        />
      )}
      {gitInfo.commit_sha && (
        <MetaItem icon={CommitOutlineIcon} value={gitInfo.commit_sha.substring(0, 7)} />
      )}
    </>
  );
}

export default GitInfoMeta;
