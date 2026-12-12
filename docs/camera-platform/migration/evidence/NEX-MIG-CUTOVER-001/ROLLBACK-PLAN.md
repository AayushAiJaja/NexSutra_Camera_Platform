# Cutover rollback instructions

Cutover changes only the target repository's new `main` ref and default-branch setting. It does not alter the extraction baseline, existing migration branches, checkpoint tags, original TechMind repository or backups.

## If checks fail before `main` creation

Do not create `main` or change the default branch. Keep the reviewed execution branch and evidence for diagnosis. Correct only cutover documentation or evidence within an authorized follow-up; rerun reviews if the substantive candidate changes.

## If `main` is created but the default-branch change fails

Leave `main` and all evidence intact. Report the exact GitHub API result and leave `migration/extracted-baseline` as default. Do not force-push, delete `main`, or attempt an automatic rollback.

## If a post-cutover integrity problem is found

Preserve `main`, all task branches and all evidence. Under owner direction only, restore the default branch to `migration/extracted-baseline` with the GitHub repository settings API. Do not delete `main` or rewrite any ref. Record the old and new default values and exact commit identities in a new execution-branch receipt.

No rollback action is executed by this plan. The extraction baseline and original source remain the recovery points; the G1 same-host backup and off-host/encryption limitations remain as documented.
