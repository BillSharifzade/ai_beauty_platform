"use client";

import { useEffect, useMemo, useState } from "react";
import { DoubleSide, PlaneGeometry, type Texture } from "three";
import { partKey } from "../config/types";
import { WRAP_RADIUS } from "../config/trio";
import type { ProductHandles } from "../handles";
import {
  bottleBodyGeometry,
  capGeometry,
  createBendableStrip,
  dipTubeGeometry,
  liquidGeometry,
  nozzleGeometry,
  pumpBaseGeometry,
  pumpHeadGeometry,
  shoulderRingGeometry,
  spoutGeometry,
  tubeFootGeometry,
} from "./geometry";
import { createImperfectionMap, createLabelTexture, loadLogoTexture } from "./textures";
import { Part } from "./Part";

/**
 * The shampoo, built in code: ten named parts.
 *
 * The wall is the one material that changed between this and the version it
 * replaces. That one used transmission, which asks the renderer to draw the
 * whole scene a second time into a texture every frame so the glass can
 * refract it; on an integrated GPU that alone halved the frame rate. A
 * translucent clearcoated wall in front of an opaque liquid reads the same
 * from a metre away and costs one draw call.
 */

const LABEL_THETA = 2.55;
const LABEL_HEIGHT = 0.56;
const ID = "shampoo";

function useAssets(compact: boolean) {
  const segments = compact ? 40 : 64;

  const assets = useMemo(() => {
    const strip = createBendableStrip(
      WRAP_RADIUS,
      LABEL_THETA,
      LABEL_HEIGHT,
      compact ? 32 : 56,
      compact ? 6 : 10,
    );
    return {
      body: bottleBodyGeometry(segments),
      liquid: liquidGeometry(segments),
      cap: capGeometry(segments),
      pumpBase: pumpBaseGeometry(segments),
      pumpHead: pumpHeadGeometry(segments),
      spout: spoutGeometry(segments),
      nozzle: nozzleGeometry(segments),
      tube: dipTubeGeometry(segments),
      foot: tubeFootGeometry(segments),
      ring: shoulderRingGeometry(segments),
      logoPlane: new PlaneGeometry(0.15, 0.15),
      strip,
      label: createLabelTexture(1024, 512),
      noise: createImperfectionMap(256),
    };
  }, [segments, compact]);

  useEffect(
    () => () => {
      assets.body.dispose();
      assets.liquid.dispose();
      assets.cap.dispose();
      assets.pumpBase.dispose();
      assets.pumpHead.dispose();
      assets.spout.dispose();
      assets.nozzle.dispose();
      assets.tube.dispose();
      assets.foot.dispose();
      assets.ring.dispose();
      assets.logoPlane.dispose();
      assets.strip.geometry.dispose();
      assets.label?.texture.dispose();
      assets.noise?.dispose();
    },
    [assets],
  );

  return assets;
}

export function Shampoo({ handles, compact }: { handles: ProductHandles; compact: boolean }) {
  const assets = useAssets(compact);
  const [logoMap, setLogoMap] = useState<Texture | null>(null);

  useEffect(() => {
    let alive = true;
    void loadLogoTexture("/brand/hb-mark.svg").then((texture) => {
      if (alive) setLogoMap(texture);
      return null;
    });
    return () => {
      alive = false;
    };
  }, []);

  // The label is set in the shop's display face; a canvas drawn before the
  // face arrives is set in the fallback. Redrawn once, when the fonts land.
  useEffect(() => {
    const label = assets.label;
    if (!label) return undefined;
    let alive = true;
    void document.fonts.ready.then(() => {
      if (alive) label.refresh();
      return null;
    });
    return () => {
      alive = false;
    };
  }, [assets]);

  useEffect(() => {
    const key = partKey(ID, "Label");
    handles.deformers.set(key, assets.strip.setBend);
    return () => {
      handles.deformers.delete(key);
    };
  }, [assets, handles]);

  const noise = assets.noise;

  return (
    <>
      <Part id={partKey(ID, "Bottle_Body")} handles={handles}>
        <mesh geometry={assets.body} renderOrder={2}>
          <meshPhysicalMaterial
            color="#ffffff"
            transparent
            opacity={0.5}
            depthWrite={false}
            roughness={0.1}
            roughnessMap={noise}
            metalness={0}
            clearcoat={1}
            clearcoatRoughness={0.06}
            specularIntensity={0.9}
            envMapIntensity={1.1}
          />
        </mesh>
      </Part>

      {/* The pearlescent shampoo. Opaque: thick shampoo is, and an opaque
          column behind a translucent wall is what makes the wall read as a
          wall rather than as fog. */}
      <Part id={partKey(ID, "Liquid")} handles={handles}>
        <mesh geometry={assets.liquid}>
          <meshPhysicalMaterial
            color="#f6eaf0"
            roughness={0.38}
            roughnessMap={noise}
            metalness={0}
            clearcoat={0.45}
            clearcoatRoughness={0.3}
            sheen={0.9}
            sheenColor="#ffd2ea"
            sheenRoughness={0.5}
            envMapIntensity={0.7}
          />
        </mesh>
      </Part>

      <Part id={partKey(ID, "Inner_Component_01")} handles={handles}>
        <mesh geometry={assets.foot}>
          <meshStandardMaterial color="#c9ced4" roughness={0.42} envMapIntensity={0.8} />
        </mesh>
      </Part>

      <Part id={partKey(ID, "Inner_Component_02")} handles={handles}>
        <mesh geometry={assets.ring}>
          <meshStandardMaterial color="#c9ced4" roughness={0.38} envMapIntensity={0.9} />
        </mesh>
      </Part>

      <Part id={partKey(ID, "Label")} handles={handles}>
        <mesh geometry={assets.strip.geometry}>
          <meshPhysicalMaterial
            map={assets.label?.texture ?? null}
            roughness={0.52}
            roughnessMap={noise}
            metalness={0}
            clearcoat={0.4}
            clearcoatRoughness={0.28}
            envMapIntensity={0.6}
          />
        </mesh>
      </Part>

      <Part id={partKey(ID, "Logo")} handles={handles}>
        <mesh geometry={assets.logoPlane} visible={logoMap !== null}>
          <meshPhysicalMaterial
            map={logoMap}
            transparent
            alphaTest={0.3}
            roughness={0.35}
            metalness={0}
            clearcoat={0.6}
            clearcoatRoughness={0.2}
            envMapIntensity={0.8}
            side={DoubleSide}
          />
        </mesh>
      </Part>

      <Part id={partKey(ID, "Pump_Tube")} handles={handles}>
        <mesh geometry={assets.tube}>
          <meshStandardMaterial color="#dfe4e8" roughness={0.28} metalness={0} envMapIntensity={0.9} />
        </mesh>
      </Part>

      <Part id={partKey(ID, "Cap")} handles={handles}>
        <mesh geometry={assets.cap}>
          <meshPhysicalMaterial
            color="#f400a1"
            roughness={0.32}
            roughnessMap={noise}
            metalness={0}
            clearcoat={0.9}
            clearcoatRoughness={0.16}
            envMapIntensity={1.05}
          />
        </mesh>
      </Part>

      <Part id={partKey(ID, "Pump_Base")} handles={handles}>
        <mesh geometry={assets.pumpBase}>
          <meshPhysicalMaterial
            color="#f0f0f3"
            roughness={0.2}
            roughnessMap={noise}
            metalness={0}
            clearcoat={1}
            clearcoatRoughness={0.05}
            envMapIntensity={1.25}
          />
        </mesh>
      </Part>

      <Part id={partKey(ID, "Pump_Head")} handles={handles}>
        <mesh geometry={assets.pumpHead}>
          <meshPhysicalMaterial
            color="#f0f0f3"
            roughness={0.2}
            roughnessMap={noise}
            metalness={0}
            clearcoat={1}
            clearcoatRoughness={0.05}
            envMapIntensity={1.25}
          />
        </mesh>
        <mesh geometry={assets.spout} position={[-0.159, -0.014, 0]} rotation={[0, 0, Math.PI / 2 + 0.14]}>
          <meshPhysicalMaterial
            color="#f0f0f3"
            roughness={0.22}
            metalness={0}
            clearcoat={1}
            clearcoatRoughness={0.06}
            envMapIntensity={1.2}
          />
        </mesh>
        <mesh geometry={assets.nozzle} position={[-0.283, -0.032, 0]} rotation={[0, 0, Math.PI / 2 + 0.14]}>
          <meshStandardMaterial color="#d8d8dd" roughness={0.35} metalness={0} side={DoubleSide} envMapIntensity={0.9} />
        </mesh>
      </Part>
    </>
  );
}
