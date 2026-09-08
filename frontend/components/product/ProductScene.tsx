"use client";

import { Canvas, useFrame, useThree } from "@react-three/fiber";
import { Suspense, useCallback, useEffect, useMemo, useRef } from "react";
import { ACESFilmicToneMapping, Box3, DirectionalLight, Group, SpotLight, Vector3 } from "three";
import { partKey, type CameraKey, type PartSpec, type Pose, type ProductDef, type SceneConfig } from "./config/types";
import { clamp01, damp, EASES, lerp, smoothstep, windowT } from "./easing";
import type { ProductHandles } from "./handles";
import { createHandles } from "./handles";
import { StudioEnvironment, StudioLights } from "./Lighting";
import { CreamJar } from "./parts/CreamJar";
import { GroundShadow } from "./parts/GroundShadow";
import { Lipstick } from "./parts/Lipstick";
import { Shampoo } from "./parts/Shampoo";
import type { ProgressStore } from "./ScrollController";

/**
 * The scene, and the one loop that drives it.
 *
 * Everything below is a pure function of the scroll progress, evaluated once
 * per frame: twenty part transforms across three products, the camera, four
 * light intensities, three pools of shadow, the label's wrap and the DOM
 * copy. No part subscribes to anything and nothing keeps state that could
 * drift out of step with the scroll, so scrubbing backwards is free and
 * exact.
 *
 * What it does not do, compared with the version it replaces: no transmission
 * pass, no contact-shadow pass, no shadow map, no adaptive pixel ratio, and
 * no rendering at all while the section is off screen. Those five were the
 * lag.
 */

/** The page's sticky bar covers the top of the pinned frame. */
const NAV_CLEARANCE_PX = 76;

interface PartExtent {
  up: number;
  down: number;
  left: number;
  right: number;
  front: number;
  measured: boolean;
}

function sampleKeys(keys: readonly CameraKey[], p: number, outPos: Vector3, outTarget: Vector3) {
  const first = keys[0];
  const last = keys[keys.length - 1];
  if (!first || !last) return;
  if (p <= first.at) {
    outPos.set(...first.position);
    outTarget.set(...first.target);
    return;
  }
  if (p >= last.at) {
    outPos.set(...last.position);
    outTarget.set(...last.target);
    return;
  }
  for (let i = 0; i < keys.length - 1; i += 1) {
    const a = keys[i];
    const b = keys[i + 1];
    if (!a || !b || p > b.at) continue;
    const t = smoothstep((p - a.at) / (b.at - a.at || 1));
    outPos.set(
      lerp(a.position[0], b.position[0], t),
      lerp(a.position[1], b.position[1], t),
      lerp(a.position[2], b.position[2], t),
    );
    outTarget.set(
      lerp(a.target[0], b.target[0], t),
      lerp(a.target[1], b.target[1], t),
      lerp(a.target[2], b.target[2], t),
    );
    return;
  }
}

function samplePairs(pairs: readonly (readonly [number, number])[], p: number): number {
  const first = pairs[0];
  const last = pairs[pairs.length - 1];
  if (!first || !last) return 0;
  if (p <= first[0]) return first[1];
  if (p >= last[0]) return last[1];
  for (let i = 0; i < pairs.length - 1; i += 1) {
    const a = pairs[i];
    const b = pairs[i + 1];
    if (!a || !b || p > b[0]) continue;
    return lerp(a[1], b[1], smoothstep((p - a[0]) / (b[0] - a[0] || 1)));
  }
  return last[1];
}

function scaledPose(pose: Pose, factor: readonly [number, number, number]): Pose {
  return {
    position: [pose.position[0] * factor[0], pose.position[1] * factor[1], pose.position[2] * factor[2]],
    rotation: pose.rotation,
    scale: pose.scale,
  };
}

/** A product's parts, flattened once so the loop never touches Object.entries. */
interface PartRef {
  key: string;
  product: ProductDef;
  name: string;
  spec: PartSpec;
  exploded: Pose;
  phase: number;
}

interface RigProps {
  config: SceneConfig;
  handles: ProductHandles;
  store: ProgressStore;
  compact: boolean;
  /** Reduced motion: the finished products, held still. */
  still: boolean;
}

function ProductRig({ config, handles, store, compact, still }: RigProps) {
  const sceneRef = useRef<Group>(null);

  const keyLight = useRef<DirectionalLight>(null);
  const fillLight = useRef<DirectionalLight>(null);
  const rimLight = useRef<SpotLight>(null);
  const accentLight = useRef<DirectionalLight>(null);

  const parts = useMemo<PartRef[]>(() => {
    const factor = compact ? config.compactExplode : ([1, 1, 1] as const);
    const out: PartRef[] = [];
    let phase = 0;
    for (const product of config.products) {
      for (const [name, spec] of Object.entries(product.parts)) {
        phase += 1.7;
        out.push({
          key: partKey(product.id, name),
          product,
          name,
          spec,
          exploded: scaledPose(spec.exploded, factor),
          phase,
        });
      }
    }
    return out;
  }, [config, compact]);

  const extents = useRef(new Map<string, PartExtent>());
  const box = useRef(new Box3());
  const worldPos = useRef(new Vector3());

  const smoothed = useRef(0);
  const mouse = useRef({ x: 0, y: 0 });
  const mouseSmooth = useRef({ x: 0, y: 0 });
  const camPos = useRef(new Vector3(...config.camera.keys[0]!.position));
  const camTarget = useRef(new Vector3(...config.camera.keys[0]!.target));
  const wantPos = useRef(new Vector3());
  const wantTarget = useRef(new Vector3());

  useEffect(() => {
    if (compact || still) return undefined;
    const onMove = (event: PointerEvent) => {
      mouse.current.x = (event.clientX / window.innerWidth) * 2 - 1;
      mouse.current.y = (event.clientY / window.innerHeight) * 2 - 1;
    };
    window.addEventListener("pointermove", onMove, { passive: true });
    return () => window.removeEventListener("pointermove", onMove);
  }, [compact, still]);

  useFrame((state, rawDelta) => {
    const delta = Math.min(rawDelta, 0.1);
    const time = state.clock.elapsedTime;
    const camera = state.camera;
    const size = state.size;

    if (still) smoothed.current = 1;
    else smoothed.current += (store.raw - smoothed.current) * damp(config.camera.lerp, delta);
    const p = smoothed.current;
    store.emit(p);

    /* ---- The composition, and each product in it ------------------------ */
    const idle = still ? 0 : smoothstep(clamp01((p - 0.88) / 0.1));
    const scene = sceneRef.current;
    if (scene) scene.rotation.y = samplePairs(config.yaw, p) + idle * config.idle.yaw * Math.sin(time * 0.35);

    const spread = compact ? config.compactSpread : 1;
    let i = 0;
    for (const product of config.products) {
      const group = handles.groups.get(product.id);
      i += 1;
      if (!group) continue;
      group.rotation.y = samplePairs(product.yaw, p);
      group.position.set(
        product.origin[0] * spread,
        product.origin[1] + idle * config.idle.float * Math.sin(time * 0.6 + i * 1.3),
        product.origin[2] * spread,
      );
      const shadow = handles.shadows.get(product.id);
      if (shadow) {
        shadow.opacity =
          windowT(p, product.shadow.window[0], product.shadow.window[1], EASES["power2.out"]) *
          product.shadow.opacity;
      }
    }

    /* ---- The parts ------------------------------------------------------ */
    const drift = still ? 0 : 1 - clamp01(p / 0.1);

    for (const part of parts) {
      const object = handles.parts.get(part.key);
      if (!object) continue;
      const spec = part.spec;
      const from = part.exploded;
      const to = spec.assembled;
      const raw = clamp01((p - spec.window[0]) / (spec.window[1] - spec.window[0] || 1));
      const t = EASES[spec.ease](raw);

      let px = lerp(from.position[0], to.position[0], t);
      let py = lerp(from.position[1], to.position[1], t);
      let pz = lerp(from.position[2], to.position[2], t);
      const rx = lerp(from.rotation[0], to.rotation[0], t);
      let ry = lerp(from.rotation[1], to.rotation[1], t);
      let rz = lerp(from.rotation[2], to.rotation[2], t);
      const sx = lerp(from.scale[0], to.scale[0], t);
      let sy = lerp(from.scale[1], to.scale[1], t);
      const sz = lerp(from.scale[2], to.scale[2], t);

      if (drift > 0 && spec.parallax > 0) {
        const amount = spec.parallax * drift;
        px += Math.sin(time * 0.42 + part.phase) * 0.035 * amount;
        py += Math.sin(time * 0.33 + part.phase * 1.7) * 0.045 * amount;
        pz += Math.sin(time * 0.28 + part.phase * 2.3) * 0.03 * amount;
        rz += Math.sin(time * 0.25 + part.phase) * 0.05 * amount;
      }

      const secondary = spec.secondary;
      if (secondary && !still) {
        if (secondary.spin) ry += secondary.spin * Math.sin(Math.PI * raw);
        if (secondary.sway) rz += secondary.sway * Math.sin(raw * Math.PI * 2.6) * (1 - raw);
        if (secondary.settle) {
          const s = clamp01((p - spec.window[1]) / 0.05);
          if (s > 0 && s < 1) py += secondary.settle * Math.sin(s * Math.PI * 2) * (1 - s);
        }
        if (secondary.drift) {
          ry += time * secondary.drift.yaw;
          rz += Math.sin(time * 0.8) * secondary.drift.roll;
        }
      }

      if (spec.fill) {
        const fill = windowT(p, spec.fill[0], spec.fill[1], EASES["power2.out"]);
        sy *= fill;
        object.visible = fill > 0.002;
      }

      object.position.set(px, py, pz);
      object.rotation.set(rx, ry, rz);
      object.scale.set(sx, sy, sz);

      const bend = spec.bend;
      if (bend) handles.deformers.get(part.key)?.(windowT(p, bend[0], bend[1], EASES["power2.out"]));
    }

    /* ---- The camera ----------------------------------------------------- */
    const keys = compact ? config.camera.keysCompact : config.camera.keys;
    sampleKeys(keys, p, wantPos.current, wantTarget.current);

    /* Fit: how far back the camera has to stand for this frame to hold every
     * part on screen. Measured from the parts' real bounding boxes after they
     * have been placed, so 1440x900, a laptop and a 390-wide phone are all
     * safe without three sets of hand-tuned keys. Parts still in flight are
     * re-measured; a part that has landed and stopped changing shape is
     * measured once. */
    const fov = compact ? config.camera.fovCompact : config.camera.fov;
    const tan = Math.tan((fov * Math.PI) / 360);
    const aspect = size.height > 0 ? size.width / size.height : 1;
    const strength = samplePairs(config.camera.fit, p);

    if (scene && strength > 0.001) {
      scene.updateMatrixWorld(true);
      const topUsable = Math.max(0.45, 1 - (2 * NAV_CLEARANCE_PX) / Math.max(1, size.height));
      let needed = 0;

      for (const part of parts) {
        const object = handles.parts.get(part.key);
        if (!object || !object.visible) continue;
        object.getWorldPosition(worldPos.current);

        let extent = extents.current.get(part.key);
        if (!extent) {
          extent = { up: 0, down: 0, left: 0, right: 0, front: 0, measured: false };
          extents.current.set(part.key, extent);
        }
        if (!extent.measured || p <= part.spec.window[1]) {
          box.current.setFromObject(object);
          if (box.current.isEmpty()) continue;
          extent.up = box.current.max.y - worldPos.current.y;
          extent.down = worldPos.current.y - box.current.min.y;
          extent.left = worldPos.current.x - box.current.min.x;
          extent.right = box.current.max.x - worldPos.current.x;
          extent.front = box.current.max.z - worldPos.current.z;
          extent.measured = true;
        }

        const dx = worldPos.current.x - wantTarget.current.x;
        const dy = worldPos.current.y - wantTarget.current.y;
        const halfY = Math.max((dy + extent.up) / topUsable, extent.down - dy, 0);
        const halfX = Math.max(dx + extent.right, extent.left - dx, 0);
        const reach =
          Math.max(halfY / tan, halfX / (tan * aspect)) * 1.05 + worldPos.current.z + extent.front;
        if (reach > needed) needed = reach;
      }

      const distance = wantPos.current.z;
      if (distance > 0 && needed > distance) {
        wantPos.current.multiplyScalar(lerp(1, needed / distance, strength));
      }
    }

    if (still) {
      camPos.current.copy(wantPos.current);
      camTarget.current.copy(wantTarget.current);
    } else {
      const k = damp(config.camera.lerp, delta);
      camPos.current.lerp(wantPos.current, k);
      camTarget.current.lerp(wantTarget.current, k);
    }

    camera.position.copy(camPos.current);
    camera.lookAt(camTarget.current);

    if (!still && !compact) {
      const k = damp(0.08, delta);
      mouseSmooth.current.x += (mouse.current.x - mouseSmooth.current.x) * k;
      mouseSmooth.current.y += (mouse.current.y - mouseSmooth.current.y) * k;
      camera.rotation.y += mouseSmooth.current.x * config.camera.parallax.x;
      camera.rotation.x += mouseSmooth.current.y * config.camera.parallax.y;
    }

    /* ---- Light ---------------------------------------------------------- */
    const hero = smoothstep(clamp01((p - 0.8) / 0.2));
    if (keyLight.current) keyLight.current.intensity = 1.9 + hero * 0.5;
    if (fillLight.current) fillLight.current.intensity = 0.6 - hero * 0.12;
    if (rimLight.current) rimLight.current.intensity = windowT(p, 0.7, 0.82, EASES["power2.out"]) * 3.4;
    if (accentLight.current) accentLight.current.intensity = windowT(p, 0.74, 0.9, EASES["power2.out"]) * 0.55;
  });

  const register = useCallback(
    (id: string) => (group: Group | null) => {
      if (!group) return undefined;
      handles.groups.set(id, group);
      return () => {
        handles.groups.delete(id);
      };
    },
    [handles],
  );

  return (
    <>
      <StudioLights keyRef={keyLight} fillRef={fillLight} rimRef={rimLight} accentRef={accentLight} />
      <group ref={sceneRef}>
        {config.products.map((product) => (
          <group key={product.id} ref={register(product.id)} position={product.origin}>
            <GroundShadow product={product} handles={handles} />
            {product.id === "shampoo" && <Shampoo handles={handles} compact={compact} />}
            {product.id === "cream" && <CreamJar handles={handles} compact={compact} />}
            {product.id === "lipstick" && <Lipstick handles={handles} compact={compact} />}
          </group>
        ))}
      </group>
    </>
  );
}

/** Reports the scene as ready once frames are actually reaching the screen.
 *  Under reduced motion the loop only renders on demand, so it asks for the
 *  few frames it needs to count. */
function ReadyProbe({ onReady }: { onReady: () => void }) {
  const frames = useRef(0);
  const invalidate = useThree((s) => s.invalidate);
  useFrame(() => {
    frames.current += 1;
    if (frames.current < 3) invalidate();
    if (frames.current === 3) onReady();
  });
  return null;
}

export function ProductScene({
  config,
  store,
  compact,
  still,
  active,
  onReady,
}: {
  config: SceneConfig;
  store: ProgressStore;
  compact: boolean;
  still: boolean;
  /** Whether the section is anywhere near the viewport. Off screen, the loop
   *  stops entirely: a canvas that keeps drawing six screens away is what
   *  makes the rest of the page scroll badly. */
  active: boolean;
  onReady: () => void;
}) {
  const handles = useMemo(() => createHandles(), []);
  const frameloop = still ? "demand" : active ? "always" : "never";

  return (
    <Canvas
      dpr={[1, compact ? 1.25 : 1.5]}
      frameloop={frameloop}
      camera={{
        fov: compact ? config.camera.fovCompact : config.camera.fov,
        position: [0, 0, 7.8],
        near: 0.1,
        far: 60,
      }}
      gl={{ antialias: true, alpha: true, stencil: false, powerPreference: "high-performance" }}
      onCreated={({ gl }) => {
        gl.toneMapping = ACESFilmicToneMapping;
        gl.toneMappingExposure = 1.05;
        // Draw calls and triangles, readable from a test run with ?perf in the
        // address: the numbers this version was built to keep small.
        if (window.location.search.includes("perf")) {
          (window as unknown as { __hbProductInfo?: unknown }).__hbProductInfo = gl.info;
        }
      }}
      shadows={false}
    >
      <Suspense fallback={null}>
        <StudioEnvironment config={config} compact={compact} />
        <ProductRig config={config} handles={handles} store={store} compact={compact} still={still} />
      </Suspense>
      <ReadyProbe onReady={onReady} />
    </Canvas>
  );
}
