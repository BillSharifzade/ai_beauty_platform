import type { ProductDef, SceneConfig, Vec3 } from "./types";

/**
 * Three Hayat Beauty products, taken apart and put back together in one
 * frame: the shampoo in the middle, the cream jar to its right and a little
 * in front, the lipstick to its left.
 *
 * Coordinates are model units, roughly decimetres. All three stand on the
 * same floor at y = -0.75 in scene space; each product's parts are authored
 * relative to its own origin. The windows follow the story rather than
 * convenience: the shampoo assembles first (8 to 66 percent), the jar joins
 * it from 30 percent, the lipstick from 44, and the last thing to happen is
 * the lipstick's cap standing itself next to the open tube at 82 percent.
 * Parts that meet mechanically overlap slightly so the fit reads as one
 * movement instead of a queue.
 */

const V0: Vec3 = [0, 0, 0];
const ONE: Vec3 = [1, 1, 1];

/** Radius the shampoo label and logo wrap at: the wall plus the thickness of
 *  a printed film. */
export const WRAP_RADIUS = 0.4235;

const SHAMPOO: ProductDef = {
  id: "shampoo",
  origin: [0, 0, 0],
  yaw: [
    [0, -0.1],
    [0.66, 0],
    [1, 0.08],
  ],
  shadow: { y: -0.752, radius: 0.78, depth: 0.55, offsetX: 0, opacity: 0.55, window: [0.28, 0.6] },
  parts: {
    Bottle_Body: {
      exploded: { position: [0.05, -0.05, 0.45], rotation: [0.1, -0.55, 0.06], scale: ONE },
      assembled: { position: V0, rotation: V0, scale: ONE },
      window: [0.08, 0.3],
      ease: "signature",
      parallax: 0.35,
      secondary: { spin: 0.12 },
    },
    Inner_Component_01: {
      exploded: { position: [-0.85, -0.7, -0.4], rotation: [0.6, 0.9, -0.4], scale: ONE },
      assembled: { position: [0, -0.56, 0], rotation: V0, scale: ONE },
      window: [0.2, 0.32],
      ease: "power2.inOut",
      parallax: 0.9,
      secondary: { spin: 0.5, sway: 0.08 },
    },
    Inner_Component_02: {
      exploded: { position: [0.75, -0.45, -0.6], rotation: [-0.7, 0.4, 0.5], scale: ONE },
      assembled: { position: [0, 0.5, 0], rotation: V0, scale: ONE },
      window: [0.22, 0.34],
      ease: "power2.inOut",
      parallax: 0.8,
      secondary: { spin: 0.4 },
    },
    Liquid: {
      exploded: { position: [0, -0.714, 0], rotation: V0, scale: ONE },
      assembled: { position: [0, -0.714, 0], rotation: V0, scale: ONE },
      window: [0.24, 0.4],
      fill: [0.24, 0.4],
      ease: "power2.out",
      parallax: 0,
      secondary: { drift: { yaw: 0.05, roll: 0.007 } },
    },
    Label: {
      exploded: { position: [0.95, -0.2, 0.62], rotation: [0.15, -0.75, 0.22], scale: ONE },
      assembled: { position: [0, 0.1, WRAP_RADIUS], rotation: V0, scale: ONE },
      window: [0.34, 0.49],
      bend: [0.38, 0.49],
      ease: "signature",
      parallax: 1,
      secondary: { sway: 0.06 },
    },
    Logo: {
      exploded: { position: [0.6, 0.65, 1.05], rotation: [-0.3, 0.6, -0.5], scale: ONE },
      assembled: { position: [0, -0.4, WRAP_RADIUS + 0.009], rotation: V0, scale: ONE },
      window: [0.4, 0.52],
      ease: "power3.out",
      parallax: 1.1,
    },
    Pump_Tube: {
      exploded: { position: [0.7, 0.35, -0.35], rotation: [0, 0, 0.55], scale: ONE },
      assembled: { position: [0, 0.05, 0], rotation: V0, scale: ONE },
      window: [0.46, 0.55],
      ease: "signature",
      parallax: 0.7,
      secondary: { sway: 0.1 },
    },
    Cap: {
      exploded: { position: [0.15, 1.25, -0.3], rotation: [-0.25, 0.8, 0.15], scale: ONE },
      assembled: { position: [0, 0.85, 0], rotation: V0, scale: ONE },
      window: [0.48, 0.58],
      ease: "signature",
      parallax: 0.5,
      secondary: { spin: 0.35, settle: 0.012 },
    },
    Pump_Base: {
      exploded: { position: [-0.65, 1.1, 0.5], rotation: [0.3, -0.6, -0.25], scale: ONE },
      assembled: { position: [0, 1.005, 0], rotation: V0, scale: ONE },
      window: [0.52, 0.62],
      ease: "signature",
      parallax: 0.6,
      secondary: { spin: 0.28 },
    },
    Pump_Head: {
      exploded: { position: [-0.2, 1.6, 0.2], rotation: [0.2, 1.1, 0.18], scale: ONE },
      assembled: { position: [0, 1.13, 0], rotation: V0, scale: ONE },
      window: [0.56, 0.66],
      ease: "power2.inOut",
      parallax: 0.55,
      secondary: { settle: 0.018 },
    },
  },
};

const CREAM: ProductDef = {
  id: "cream",
  origin: [1.5, -0.42, 0.55],
  yaw: [
    [0, 0.2],
    [0.7, 0],
    [1, -0.12],
  ],
  shadow: { y: -0.331, radius: 0.6, depth: 0.55, offsetX: 0, opacity: 0.5, window: [0.42, 0.68] },
  parts: {
    Jar: {
      exploded: { position: [0.55, 0.85, 0.45], rotation: [0.5, -0.6, 0.3], scale: ONE },
      assembled: { position: V0, rotation: V0, scale: ONE },
      window: [0.3, 0.44],
      ease: "signature",
      parallax: 0.6,
      secondary: { spin: 0.3, settle: 0.01 },
    },
    Cream: {
      exploded: { position: [0, -0.26, 0], rotation: V0, scale: ONE },
      assembled: { position: [0, -0.26, 0], rotation: V0, scale: ONE },
      window: [0.4, 0.54],
      fill: [0.4, 0.54],
      ease: "power2.out",
      parallax: 0,
      secondary: { drift: { yaw: 0.03, roll: 0.004 } },
    },
    Seal: {
      exploded: { position: [-0.7, 1.05, 0.3], rotation: [0.4, 0.2, -0.5], scale: ONE },
      assembled: { position: [0, 0.23, 0], rotation: V0, scale: ONE },
      window: [0.5, 0.58],
      ease: "power2.inOut",
      parallax: 0.8,
      secondary: { spin: 0.5, sway: 0.06 },
    },
    Lid: {
      exploded: { position: [0.25, 1.55, -0.25], rotation: [-0.4, 0.9, 0.3], scale: ONE },
      assembled: { position: [0, 0.37, 0], rotation: V0, scale: ONE },
      window: [0.58, 0.68],
      ease: "signature",
      parallax: 0.5,
      secondary: { spin: 0.6, settle: 0.012 },
    },
    Lid_Logo: {
      exploded: { position: [0.95, 1.3, 0.6], rotation: [-1.2, 0.3, 0.4], scale: ONE },
      assembled: { position: [0, 0.469, 0], rotation: [-Math.PI / 2, 0, 0], scale: ONE },
      window: [0.62, 0.7],
      ease: "power3.out",
      parallax: 0.9,
    },
  },
};

const LIPSTICK: ProductDef = {
  id: "lipstick",
  origin: [-1.35, -0.15, 0.6],
  yaw: [
    [0, -0.25],
    [0.75, 0],
    [1, 0.14],
  ],
  shadow: { y: -0.601, radius: 0.62, depth: 0.5, offsetX: 0.22, opacity: 0.5, window: [0.54, 0.84] },
  parts: {
    Base: {
      exploded: { position: [-0.7, 0.55, 0.4], rotation: [0.6, 0.5, 0.9], scale: ONE },
      assembled: { position: [0, -0.25, 0], rotation: V0, scale: ONE },
      window: [0.44, 0.56],
      ease: "signature",
      parallax: 0.5,
      secondary: { spin: 0.4, settle: 0.01 },
    },
    Tube: {
      exploded: { position: [-0.35, 1.25, -0.3], rotation: [0.2, 0.3, 0.7], scale: ONE },
      assembled: { position: [0, 0.2, 0], rotation: V0, scale: ONE },
      window: [0.52, 0.62],
      ease: "power2.inOut",
      parallax: 0.7,
      secondary: { sway: 0.08 },
    },
    Bullet: {
      exploded: { position: [0, 0.3, 0], rotation: V0, scale: ONE },
      assembled: { position: [0, 0.3, 0], rotation: V0, scale: ONE },
      window: [0.58, 0.7],
      fill: [0.58, 0.7],
      ease: "power2.out",
      parallax: 0,
    },
    Band: {
      exploded: { position: [-1.05, 0.05, 0.25], rotation: [1.2, 0.2, 0.3], scale: ONE },
      assembled: { position: [0, 0.1, 0], rotation: V0, scale: ONE },
      window: [0.62, 0.7],
      ease: "power2.inOut",
      parallax: 0.9,
      secondary: { spin: 0.6 },
    },
    // The cap does not close: the finished shot is the lipstick open, with its
    // cap standing beside it. Closing it would hide the one part that moved.
    Cap: {
      exploded: { position: [-0.85, 1.45, 0.55], rotation: [0.8, -0.5, 0.6], scale: ONE },
      assembled: { position: [0.52, -0.2, 0.22], rotation: [0, 0.35, 0], scale: ONE },
      window: [0.72, 0.82],
      ease: "signature",
      parallax: 0.6,
      secondary: { spin: 0.3, settle: 0.014 },
    },
  },
};

export const TRIO: SceneConfig = {
  // Engineering view first, then a slow turn into the three-quarter.
  yaw: [
    [0, -0.22],
    [0.6, 0],
    [0.86, 0.1],
    [1, 0.16],
  ],

  camera: {
    fov: 30,
    fovCompact: 32,
    keys: [
      { at: 0, position: [0.5, 0.35, 7.8], target: [0.1, 0.05, 0.2] },
      // 30%: close enough to read the wall and the liquid as materials.
      { at: 0.3, position: [0.25, 0.15, 6.4], target: [0, 0, 0] },
      // 45%: the label, square on.
      { at: 0.45, position: [0.05, 0.05, 6.0], target: [0.05, 0.08, 0.1] },
      // 62%: the jar, as the lid seats.
      { at: 0.62, position: [1.1, 0.55, 5.4], target: [1.45, 0.05, 0.55] },
      // 78%: the lipstick, as the cap stands itself up.
      { at: 0.78, position: [-0.95, 0.4, 5.0], target: [-1.3, 0.15, 0.6] },
      { at: 0.88, position: [0.1, 0.2, 7.4], target: [0.1, 0, 0.3] },
      // The closing frame looks left of the trio, which slides the products
      // right and opens the left half for the copy.
      { at: 1, position: [0.1, 0.2, 7.2], target: [-0.95, 0, 0.3] },
    ],
    keysCompact: [
      { at: 0, position: [0.4, 0.4, 11.8], target: [0.1, 0.1, 0.2] },
      { at: 0.3, position: [0.2, 0.15, 9.8], target: [0, 0, 0] },
      { at: 0.45, position: [0.05, 0.05, 9.2], target: [0.05, 0.08, 0.1] },
      { at: 0.62, position: [1.2, 0.6, 8.2], target: [1.45, 0.05, 0.55] },
      { at: 0.78, position: [-1.0, 0.45, 7.8], target: [-1.3, 0.15, 0.6] },
      { at: 0.88, position: [0.1, 0.25, 11.2], target: [0.1, 0, 0.3] },
      // Portrait has no left half to give away, so the trio rides up and the
      // copy takes the bottom of the screen.
      { at: 1, position: [0.1, 0.25, 11.0], target: [0.05, -1.05, 0.3] },
    ],
    parallax: { x: 0.015, y: 0.01 },
    lerp: 0.12,
    // Everything in frame while parts are flying; the two detail shots are
    // deliberate crops; the finished trio is whole.
    fit: [
      [0, 1],
      [0.56, 1],
      [0.62, 0],
      [0.8, 0],
      [0.88, 1],
      [1, 1],
    ],
  },

  compactExplode: [0.5, 0.85, 0.8],
  compactSpread: 0.68,
  idle: { float: 0.012, yaw: 0.02 },
  environment: { resolution: 128, resolutionCompact: 96 },
  products: [SHAMPOO, CREAM, LIPSTICK],
};
