import type { EaseName } from "../easing";

/**
 * The contract between the products and the scroll rig.
 *
 * Everything the assembly sequence knows about the three products lives in a
 * value of this shape. The rig reads it and nothing else: a fourth product is
 * a new entry in `products` plus a component that draws its parts, not a new
 * controller.
 */

export type Vec3 = readonly [number, number, number];

export interface Pose {
  position: Vec3;
  rotation: Vec3;
  scale: Vec3;
}

/**
 * The small movements that stop the assembly reading as a queue of linear
 * tweens. All of them peak mid-travel and are gone by the time the part
 * lands: a bounce at the end of a mechanical fit is a cartoon.
 */
export interface SecondaryMotion {
  /** Extra yaw, radians, peaking halfway through the travel. */
  spin?: number;
  /** Damped roll oscillation while the part is in flight, radians. */
  sway?: number;
  /** One damped nudge along Y just after the part lands, world units. */
  settle?: number;
  /** Slow motion that never ends, for things that are not solid. */
  drift?: { yaw: number; roll: number };
}

export interface PartSpec {
  /** Where the part hangs before assembly, in the product's own space. */
  exploded: Pose;
  assembled: Pose;
  /** Scroll progress window in which the part travels. */
  window: readonly [number, number];
  ease: EaseName;
  /** Depth factor for the idle drift of the exploded stage (0 = still). */
  parallax: number;
  secondary?: SecondaryMotion;
  /** Parts that fill instead of flying: local scale.y runs 0 to 1 here. */
  fill?: readonly [number, number];
  /** Parts whose geometry wraps onto a body: the bend runs 0 to 1 here. */
  bend?: readonly [number, number];
}

export interface CameraKey {
  /** Scroll progress this key belongs to. */
  at: number;
  position: Vec3;
  /** Where the camera looks. Moving this, not the products, is how the
   *  composition slides off centre to make room for the closing copy. */
  target: Vec3;
}

export interface ProductDef {
  id: string;
  /** Where the assembled product stands in the scene. Parts are authored
   *  relative to this point. */
  origin: Vec3;
  /** The product's own turn over the scroll, on top of the scene's: [progress, radians]. */
  yaw: readonly (readonly [number, number])[];
  /** The baked pool of shadow under it: a textured plane, no shadow map. */
  shadow: {
    /** Height of the floor, in the product's space. */
    y: number;
    /** Half-width of the pool, world units. */
    radius: number;
    /** How much the pool is squashed front to back. */
    depth: number;
    /** Where the pool's centre sits relative to the origin, in x. */
    offsetX: number;
    opacity: number;
    /** The shadow only makes sense once the product stands on the floor. */
    window: readonly [number, number];
  };
  parts: Readonly<Record<string, PartSpec>>;
}

export interface SceneConfig {
  /** Yaw of the whole composition over the scroll: [progress, radians]. */
  yaw: readonly (readonly [number, number])[];
  camera: {
    fov: number;
    fovCompact: number;
    keys: readonly CameraKey[];
    /** Portrait needs its own framing: it is far narrower than it is short. */
    keysCompact: readonly CameraKey[];
    /** Mouse parallax in radians, applied on top of the look-at. */
    parallax: { x: number; y: number };
    /** Per-frame approach factor toward the target framing. */
    lerp: number;
    /**
     * How strictly the frame must hold every part, by progress: [progress, 0 to 1].
     * At 1 the camera pulls back until nothing is cropped; at 0 the authored
     * keys are obeyed exactly, which is what a detail shot is.
     */
    fit: readonly (readonly [number, number])[];
  };
  /** Exploded offsets are multiplied per axis on small screens. */
  compactExplode: Vec3;
  /** How much closer the products stand to each other on a phone: a portrait
   *  frame is narrow, and three products at desktop spacing make the camera
   *  back off until each is a thumbnail. Multiplies the origins' x and z. */
  compactSpread: number;
  idle: {
    /** Vertical float amplitude of the finished shot, world units. */
    float: number;
    /** Yaw amplitude of the finished shot, radians. */
    yaw: number;
  };
  environment: {
    resolution: number;
    resolutionCompact: number;
  };
  products: readonly ProductDef[];
}

/** The key a part is registered under: the product's id and the part's name. */
export const partKey = (product: string, part: string): string => `${product}/${part}`;
