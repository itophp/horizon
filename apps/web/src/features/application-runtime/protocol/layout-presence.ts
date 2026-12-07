// Registered components can return null, fragments or plain text. Their actual
// output determines whether the surrounding layout takes a track (and a gap).
const layoutSelector = "[data-layout-id][data-layout-kind]";
const emptyAttribute = "data-layout-empty";

function updateLayout(layout: Element) {
  const occupied = Array.from(layout.childNodes).some((node) => {
    if (node.nodeType === Node.TEXT_NODE)
      return Boolean(node.textContent?.trim());
    return (
      node instanceof Element &&
      !node.matches(
        `[hidden], [${emptyAttribute}], input[type="hidden"], template, script, style`,
      )
    );
  });
  const empty = !occupied;
  if (layout.hasAttribute(emptyAttribute) === empty) return false;
  layout.toggleAttribute(emptyAttribute, empty);
  return true;
}

function updateSubtree(element: Element) {
  Array.from(element.querySelectorAll(layoutSelector))
    .reverse()
    .forEach(updateLayout);
  if (element.matches(layoutSelector)) updateLayout(element);
}

export function observeLayoutPresence(page: HTMLDivElement | null) {
  if (!page) return;
  updateSubtree(page);
  const observer = new MutationObserver((records) => {
    for (const record of records) {
      for (const added of record.addedNodes) {
        if (added instanceof Element) updateSubtree(added);
      }
      // A layout's own hidden attribute changes its parent's occupancy.
      const parent =
        record.type === "childList" && record.target instanceof Element
          ? record.target
          : record.target.parentElement;
      let layout = parent?.closest(layoutSelector);
      while (layout && page.contains(layout) && updateLayout(layout)) {
        layout = layout.parentElement?.closest(layoutSelector);
      }
    }
  });
  observer.observe(page, {
    childList: true,
    subtree: true,
    characterData: true,
    attributes: true,
    attributeFilter: ["hidden"],
  });
  return () => {
    observer.disconnect();
    page
      .querySelectorAll(`[${emptyAttribute}]`)
      .forEach((layout) => layout.removeAttribute(emptyAttribute));
  };
}
