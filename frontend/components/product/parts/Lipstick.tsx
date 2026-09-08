"use client";

import { useEffect, useMemo, useState } from "react";
import { DoubleSide, PlaneGeometry, type Texture } from "three";
import { partKey } from "../config/types";
import type { ProductHandles } from "../handles";
import {
  bulletGeometry,
  lipstickBandGeometry,
  lipstickBaseGeometry,
  lipstickCapGeometry,
  lipstickTubeGeometry,
} from "./geometry";
import { createImperfectionMap, loadLogoTexture } from "./textures";
import { Part } from "./Part";

/**
 * The lipstick: five parts, black lacquer with a gold band and the brand's
 * pink for the bullet.
 *
 * The bullet is a fill: its pivot is the mouth of the inner tube and scale.y
 * is how far it has been turned up, which is the one motion a lipstick has.
 * The cap carries the mark on its side and, at the end, stands next to the
 * open tube rather than closing it.
 */

const ID = "lipstick";

export function Lipstick({ handles, compact }: { handles: ProductHandles; compact: boolean }) {
  const segments = compact ? 40 : 64;
  const assets = useMemo(
    () => ({
      base: lipstickBaseGeometry(segments),
      tube: lipstickTubeGeometry(segments),
      bullet: bulletGeometry(segments),
      band: lipstickBandGeometry(segments),
      cap: lipstickCapGeometry(segments),
      logoPlane: new PlaneGeometry(0.1, 0.1),
      noise: createImperfectionMap(256),
    }),
    [segments],
  );
  useEffect(
    () => () => {
      assets.base.dispose();
      assets.tube.dispose();
      assets.bullet.dispose();
      assets.band.dispose();
      assets.cap.dispose();
      assets.logoPlane.dispose();
      assets.noise?.dispose();
    },
    [assets],
  );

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

  const lacquer = (
    <meshPhysicalMaterial
      color="#141419"
      roughness={0.18}
      roughnessMap={assets.noise}
      metalness={0.05}
      clearcoat={1}
      clearcoatRoughness={0.08}
      envMapIntensity={1.2}
    />
  );

  return (
    <>
      <Part id={partKey(ID, "Base")} handles={handles}>
        <mesh geometry={assets.base}>{lacquer}</mesh>
      </Part>

      <Part id={partKey(ID, "Tube")} handles={handles}>
        <mesh geometry={assets.tube}>
          <meshStandardMaterial color="#d6d9de" metalness={0.85} roughness={0.32} envMapIntensity={1.1} />
        </mesh>
      </Part>

      <Part id={partKey(ID, "Bullet")} handles={handles}>
        <mesh geometry={assets.bullet}>
          <meshPhysicalMaterial
            color="#f400a1"
            roughness={0.5}
            metalness={0}
            clearcoat={0.15}
            clearcoatRoughness={0.5}
            sheen={0.4}
            sheenColor="#ff9ad9"
            envMapIntensity={0.7}
          />
        </mesh>
      </Part>

      <Part id={partKey(ID, "Band")} handles={handles}>
        <mesh geometry={assets.band}>
          <meshStandardMaterial color="#d8b56b" metalness={0.95} roughness={0.28} envMapIntensity={1.2} />
        </mesh>
      </Part>

      <Part id={partKey(ID, "Cap")} handles={handles}>
        <mesh geometry={assets.cap}>{lacquer}</mesh>
        <mesh geometry={assets.logoPlane} position={[0, 0.06, 0.173]} visible={logoMap !== null}>
          <meshPhysicalMaterial
            map={logoMap}
            transparent
            alphaTest={0.3}
            roughness={0.3}
            metalness={0}
            clearcoat={0.6}
            clearcoatRoughness={0.2}
            envMapIntensity={0.8}
            side={DoubleSide}
          />
        </mesh>
      </Part>
    </>
  );
}
