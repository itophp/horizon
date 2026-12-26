// Runtime pages are mounted inside the authenticated workspace. This audience
// marker is not an IAM grant and never appears in the session's permissions.
export function runtimeAllows(
  permissions: readonly string[],
  permission?: string,
) {
  return (
    !permission ||
    permission === "authenticated" ||
    permissions.includes(permission)
  );
}
