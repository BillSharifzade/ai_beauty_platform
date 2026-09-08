import type { Group, Material, Object3D } from "three";

/**
 * The wiring between the components that draw the products and the rig that
 * animates them.
 *
 * Deliberately not React state: the rig writes to these objects sixty times a
 * second, and a re-render per frame would be the whole performance budget.
 * The maps are filled by ref callbacks and read inside the one useFrame.
 */
export interface ProductHandles {
  /** One group per product, keyed by product id: the rig turns and floats these. */
  groups: Map<string, Group>;
  /** Every named part, keyed by `product/part`. */
  parts: Map<string, Object3D>;
  /** Parts that change shape rather than place (the label wraps). */
  deformers: Map<string, (t: number) => void>;
  /** The baked shadow under each product, keyed by product id. */
  shadows: Map<string, Material>;
}

export function createHandles(): ProductHandles {
  return { groups: new Map(), parts: new Map(), deformers: new Map(), shadows: new Map() };
}
