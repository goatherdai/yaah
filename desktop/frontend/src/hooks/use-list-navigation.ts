import { useEffect, useState, type KeyboardEvent } from "react";

/**
 * Combobox list navigation: the input keeps focus and owns the arrow keys while
 * `aria-activedescendant` points at the highlighted option. Keeps the palette
 * usable without reaching for the mouse.
 */
export function useListNavigation(count: number, onSelect: (index: number) => void, idPrefix: string) {
  const [active, setActive] = useState(0);
  const lastIndex = Math.max(0, count - 1);
  const activeIndex = Math.min(active, lastIndex);

  // A new query changes the list; start from its first entry.
  useEffect(() => {
    setActive(0);
  }, [count]);

  const onKeyDown = (event: KeyboardEvent) => {
    if (count === 0) return;
    switch (event.key) {
      case "ArrowDown":
        event.preventDefault();
        setActive(activeIndex === lastIndex ? 0 : activeIndex + 1);
        break;
      case "ArrowUp":
        event.preventDefault();
        setActive(activeIndex === 0 ? lastIndex : activeIndex - 1);
        break;
      case "Home":
        event.preventDefault();
        setActive(0);
        break;
      case "End":
        event.preventDefault();
        setActive(lastIndex);
        break;
      case "Enter":
        event.preventDefault();
        onSelect(activeIndex);
        break;
      default:
        break;
    }
  };

  return {
    activeIndex,
    setActive,
    onKeyDown,
    optionId: (index: number) => `${idPrefix}-option-${index}`,
    activeOptionId: `${idPrefix}-option-${activeIndex}`,
  };
}
