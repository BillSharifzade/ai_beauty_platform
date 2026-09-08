"use client";

import { useCallback, useEffect, useMemo } from "react";
import type { Material } from "three";
import type { ProductDef } from "../config/types";
import type { ProductHandles } from "../handles";
import { createGroundShadowTexture } from "./textures";

/**
 * The pool of shadow a product stands in.
 *
 * A plane with a radial gradient painted on it, and nothing else. The version
 * this replaces rendered a depth pass and blurred it twice every frame to
 * get the same soft ellipse; for a product that never leaves the floor once
 * it has landed, a picture of a shadow is the shadow. The rig fades it in as
 * the product touches down.
 */
export function GroundShadow({
  product,
  handles,
}: {
  product: ProductDef;
  handles: ProductHandles;
}) {
  const texture = useMemo(() => createGroundShadowTexture(256), []);

  useEffect(() => () => texture?.dispose(), [texture]);

  const ref = useCallback(
    (material: Material | null) => {
      if (!material) return undefined;
      handles.shadows.set(product.id, material);
      return () => {
        handles.shadows.delete(product.id);
      };
    },
    [handles, product.id],
  );

  const { radius, depth, offsetX, y } = product.shadow;
  return (
    <mesh position={[offsetX, y + 0.003, 0]} rotation={[-Math.PI / 2, 0, 0]} renderOrder={-1}>
      <planeGeometry args={[radius * 2, radius * 2 * depth]} />
      <meshBasicMaterial
        ref={ref}
        map={texture}
        transparent
        opacity={0}
        depthWrite={false}
        toneMapped={false}
        color="#000000"
      />
    </mesh>
  );
}
