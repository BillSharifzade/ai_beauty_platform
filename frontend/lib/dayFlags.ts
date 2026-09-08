/**
 * The day's flags — what happened that has nothing to do with a jar.
 *
 * Mirrors internal/skin/rhythm.go DayFlags: same keys, same order. The chips
 * in the tracker's «Ритм дня» row and in the diary entry form are the same
 * list because they record the same fact on the same entry.
 */
export const DAY_FLAGS: { key: string; label: string }[] = [
  { key: "workout", label: "Тренировка" },
  { key: "sun", label: "Много солнца" },
  { key: "sleep_short", label: "Мало спала" },
  { key: "travel", label: "Поездка" },
  { key: "new_product", label: "Новое средство" },
  { key: "stress", label: "Стресс" },
  { key: "cycle", label: "Цикл" },
  { key: "sweets", label: "Сладкое" },
];
