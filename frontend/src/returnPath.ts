export function localReturnPath(path: string, origin: string): string {
  if (!path.startsWith("/") || path.startsWith("//")) return "/store";
  try {
    const target = new URL(path, origin);
    if (target.origin === origin && !target.pathname.startsWith("//")) {
      return target.pathname + target.search + target.hash;
    }
  } catch {
    // Invalid redirect targets use the storefront.
  }
  return "/store";
}
